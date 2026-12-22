package people

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// CompletionComment is one text of the section *Rückmeldungen aus den Angeboten* of the *Jahresbericht* (REQ-CUST-ACAD-014): a teacher's
// comment of one epoch, or the year summary of a module (Epoch 0).
type CompletionComment struct {
	Epoch        int
	Module, Text string
}

// CompletionComments gives the *Jahresbericht* (feature learning) the texts of a student's offerings in a school year; epochs implements it
// (evaluation.Comments). A feature never imports another one, so the interface lives in core (ADR-24).
type CompletionComments interface {
	CommentsOf(ctx context.Context, tx pgx.Tx, now time.Time, studentID, yearID string) ([]CompletionComment, error)
}

// NoCompletionComments is the default while epochs is off: no section.
type NoCompletionComments struct{}

// CommentsOf returns nothing.
func (NoCompletionComments) CommentsOf(context.Context, pgx.Tx, time.Time, string, string) ([]CompletionComment, error) {
	return nil, nil
}
