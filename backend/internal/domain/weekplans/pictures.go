package weekplans

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/blob"
	"github.com/helios57/schulkern/backend/internal/core/command"
	"github.com/helios57/schulkern/backend/internal/core/pictures"
	"github.com/helios57/schulkern/backend/internal/core/session"
	weekplansv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/weekplans/v1"
)

const (
	// maxFile is the largest file of a picture: one frame of the connection holds it.
	maxFile = 200 << 10
	// PictureSide is the longer side of a stored picture in pixels: sharp enough for a large print, small enough for a file with the plans of a school career.
	PictureSide = 800
	// maxPictureName is the longest name of a picture of the collection.
	maxPictureName = 80
	// maxWaiting is how many pictures of a person may belong to no task, and waitingFor how long such a one stays.
	maxWaiting = 50
	waitingFor = 24 * time.Hour
)

// AddWeekPlanPicture adds a picture. See the contract in weekplans.proto.
func (s *Service) AddWeekPlanPicture(ctx context.Context, req *weekplansv1.AddWeekPlanPictureRequest) (*weekplansv1.AddWeekPlanPictureResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	name, err := command.Text("name", req.GetName(), maxPictureName)
	if err != nil || req.GetSchool() && name == "" {
		return nil, command.Invalid("name")
	}
	if req.GetSchool() && !p.Roles.Has(authz.RoleSchoolAdmin) {
		return nil, command.Denied("school")
	}
	if len(req.GetData()) > maxFile {
		return nil, command.Invalid("data")
	}
	drawn, err := pictures.Redraw(req.GetData(), PictureSide)
	if err != nil {
		return nil, command.Invalid("data")
	}
	out := &weekplansv1.AddWeekPlanPictureResponse{}
	if err := s.run.Change(ctx, p, req.GetIdempotencyKey(), "AddWeekPlanPicture", out, func(tx pgx.Tx, now time.Time) error {
		if !p.Roles.Has(authz.RoleSchoolAdmin) {
			mine, err := s.sights(ctx, tx, now, p)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(mine, makes) {
				return errDenied
			}
		}
		var waiting int
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FROM week_plan_pictures p WHERE NOT p.school AND p.uploaded_by = $1::uuid
			  AND NOT EXISTS (SELECT 1 FROM week_plan_tasks t WHERE t.picture_id = p.picture_id)`, p.UserID).Scan(&waiting); err != nil {
			return err
		}
		if waiting >= maxWaiting && !req.GetSchool() {
			return command.Refused("too_many")
		}
		if out.PictureId, err = StorePicture(ctx, tx, s.blobs, now, p.UserID, name, req.GetSchool(), drawn); errors.Is(err, blob.ErrFull) {
			return status.Error(codes.ResourceExhausted, "full")
		}
		return err
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// StorePicture stores a drawn picture with its row and returns its id; also for the demo (internal/seed).
func StorePicture(ctx context.Context, tx pgx.Tx, blobs *blob.Store, now time.Time, userID, name string, school bool, x pictures.Drawn) (id string, err error) {
	if err := blob.LockWrite(ctx, tx); err != nil {
		return "", err
	}
	file, err := blobs.Put(x.JPEG)
	if err != nil {
		return "", err
	}
	if err := tx.QueryRow(ctx, `
		INSERT INTO week_plan_pictures (name, school, file_sha256, width, height, uploaded_by, uploaded_at) VALUES ($1, $2, $3, $4, $5, NULLIF($6, '')::uuid, $7)
		RETURNING picture_id::text`, name, school, file, x.Width, x.Height, userID, now).Scan(&id); err != nil {
		return "", fmt.Errorf("weekplans: storing a picture: %w", err)
	}
	return id, nil
}

// ListWeekPlanPictures lists the collection of the school. See the contract in weekplans.proto.
func (s *Service) ListWeekPlanPictures(ctx context.Context, _ *weekplansv1.ListWeekPlanPicturesRequest) (*weekplansv1.ListWeekPlanPicturesResponse, error) {
	out := &weekplansv1.ListWeekPlanPicturesResponse{}
	if err := s.run.Read(ctx, "listing the pictures of the school", func(tx pgx.Tx, _ time.Time) error {
		rows, err := tx.Query(ctx, `SELECT picture_id::text, name FROM week_plan_pictures WHERE school ORDER BY name COLLATE "und-x-icu", picture_id`)
		if err != nil {
			return err
		}
		out.Pictures, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (*weekplansv1.WeekPlanOption, error) {
			x := &weekplansv1.WeekPlanOption{}
			return x, r.Scan(&x.Id, &x.Name)
		})
		return err
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// GetWeekPlanPicture reads a picture. See the contract in weekplans.proto.
func (s *Service) GetWeekPlanPicture(ctx context.Context, req *weekplansv1.GetWeekPlanPictureRequest) (*weekplansv1.GetWeekPlanPictureResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if !command.IsUUID(req.GetPictureId()) {
		return nil, command.Invalid("picture_id")
	}
	if id := req.GetTaskId(); id != "" && !command.IsUUID(id) {
		return nil, command.Invalid("task_id")
	}
	out := &weekplansv1.GetWeekPlanPictureResponse{}
	if err := s.run.Read(ctx, "reading a picture of a week plan", func(tx pgx.Tx, now time.Time) error {
		var file string
		var err error
		if req.GetTaskId() == "" {
			staff := p.Roles&(authz.RoleTeacher|authz.RoleSchoolAdmin) != 0
			err = tx.QueryRow(ctx, `SELECT file_sha256 FROM week_plan_pictures WHERE picture_id = $1::uuid AND $3 AND (school OR uploaded_by = $2::uuid)`,
				req.GetPictureId(), p.UserID, staff).Scan(&file)
		} else {
			var student string
			var released bool
			err = tx.QueryRow(ctx, `
				SELECT x.file_sha256, p.student_id::text, p.released_at IS NOT NULL FROM week_plan_tasks t JOIN week_plans p USING (plan_id) JOIN week_plan_pictures x USING (picture_id)
				WHERE t.task_id = $1::uuid AND x.picture_id = $2::uuid`, req.GetTaskId(), req.GetPictureId()).Scan(&file, &student, &released)
			if err == nil {
				x, e := s.one(ctx, tx, now, p, student)
				if status.Code(e) == codes.PermissionDenied || e == nil && !released && !x.makes {
					return command.Missing("picture")
				}
				err = e
			}
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return command.Missing("picture")
		}
		if err != nil {
			return err
		}
		out.Data, err = s.blobs.Get(file)
		return err
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// checkPicture holds the picture of a task to save until the commit: one of the collection, one the caller added, or one that a plan of the child has already.
func checkPicture(ctx context.Context, tx pgx.Tx, p session.Principal, studentID, pictureID string) error {
	err := tx.QueryRow(ctx, `
		SELECT picture_id::text FROM week_plan_pictures x WHERE picture_id = $1::uuid AND (school OR uploaded_by = $2::uuid
		    OR EXISTS (SELECT 1 FROM week_plan_tasks t JOIN week_plans w USING (plan_id) WHERE t.picture_id = x.picture_id AND w.student_id = $3::uuid))
		FOR KEY SHARE`, pictureID, p.UserID, studentID).Scan(&pictureID)
	if errors.Is(err, pgx.ErrNoRows) {
		return command.Missing("picture")
	}
	return err
}

// RemoveWeekPlanPicture takes a picture out of the collection. See the contract in weekplans.proto.
func (s *Settings) RemoveWeekPlanPicture(ctx context.Context, req *weekplansv1.RemoveWeekPlanPictureRequest) (*weekplansv1.RemoveWeekPlanPictureResponse, error) {
	p, err := command.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if !command.IsUUID(req.GetPictureId()) {
		return nil, command.Invalid("picture_id")
	}
	out := &weekplansv1.RemoveWeekPlanPictureResponse{}
	if err := s.run.Change(ctx, p, req.GetIdempotencyKey(), "RemoveWeekPlanPicture", out, func(tx pgx.Tx, _ time.Time) error {
		tag, err := tx.Exec(ctx, `UPDATE week_plan_pictures SET school = false WHERE picture_id = $1::uuid AND school`, req.GetPictureId())
		if err == nil && tag.RowsAffected() == 0 {
			return command.Missing("picture")
		}
		return err
	}); err != nil {
		return nil, err
	}
	return out, nil
}
