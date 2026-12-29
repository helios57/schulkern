package importer

import (
	"fmt"
	"io"
	"strings"
)

// texts say what is wrong with a row and what to do; {detail} is the value, {column} the column.
var texts = map[string]string{
	"exists":           "Already there, skipped: what stands in Schulkern stays.",
	"id_missing":       "The row has no external_id. Enter a unique external_id.",
	"id_duplicate":     "The external_id {detail} is already further up in the file. Use each external_id only once.",
	"value_missing":    "A value is missing in the column {column}. Enter the value.",
	"value_too_long":   "The text in the column {column} is too long. Shorten the text (title and topic 120, group 20, description 4000, other texts 2000 characters; at most 15 learning goals of 200 characters).",
	"kind_invalid":     "The module format \"{detail}\" is not one of the six formats. Enter GUIDED, GUIDED_TASKS, TASKS, SELF, STUDY_TIME or OFFER.",
	"hours_invalid":    "The hours in the column {column} are invalid. Enter half hours from 0.5 to 99.5; leave it empty for STUDY_TIME and OFFER.",
	"subject_unknown":  "The subject \"{detail}\" is not in the school's list. Add the subject in the settings of the school or correct the name.",
	"owner_unknown":    "The owner {detail} is unknown. Add the teacher in *Personen* first or correct the ID.",
	"module_unknown":   "The module {detail} of the offering was not imported. Fix the module in modules.csv or adjust the ID in the offering.",
	"module_archived":  "The module {detail} is archived. Restore the module first.",
	"epoch_unknown":    "\"{detail}\" does not exist. Enter an epoch number of the current school year.",
	"epoch_mixed":      "The offering belongs to {detail}; one import covers one epoch. Import the offerings of another epoch in a file of their own.",
	"owner_locked":     "The account of the owner {detail} is locked. Unlock the account first or enter another owner.",
	"weekday_invalid":  "The weekday \"{detail}\" is invalid. Enter Mo, Di, Mi, Do or Fr.",
	"window_unknown":   "The time window \"{detail}\" does not exist. Enter a window of the grid; an offering takes one or two consecutive windows.",
	"time_both":        "Time windows or own time, not both. Enter either the windows or the own start and end time.",
	"time_invalid":     "The time of the row is invalid. Enter start and end as HH:MM, the end after the start, with a weekday; with no fixed time leave everything empty.",
	"offer_needs_time": "A module of the format \"Activity\" needs a fixed time. Enter the weekday and the time window, or the start and the end.",
	"grid_unknown":     "The time grid \"{detail}\" does not exist. Enter the name of a time grid of the school or leave the column empty.",
	"room_unknown":     "The room \"{detail}\" is unknown. Add the room in the settings of the school or correct the name.",
	"teacher_unknown":  "Teacher {detail} unknown. Add the teacher in *Personen* first or correct the ID.",
	"teacher_locked":   "The account of {detail} is locked. Unlock the account first or enter another teacher.",
	"teacher_count":    "More than two teachers given. Enter at most two IDs, separated by |.",
	"number_invalid":   "The value \"{detail}\" in the column {column} is invalid. Enter a whole number in the allowed range (pass mark 0 to 100, places 1 to 999, minimum not above the maximum).",
	"encoding":         "The file is not UTF-8 text. Save it as UTF-8.",
	"missing_column":   "The column {column} is missing in the file. Add the column {column} to the header line.",
	"columns":          "The row does not have as many fields as the header. Check the separators and quotation marks of the row.",
	"too_many_rows":    "The file has more than 2000 rows. Split the file into smaller files.",
}

// String is the problem as the operator reads it: where it is, what is wrong and what to do.
func (i Issue) String() string {
	where := i.File
	if i.Line > 0 {
		where = fmt.Sprintf("%s:%d", i.File, i.Line)
	}
	if i.ExternalID != "" {
		where += " " + i.ExternalID
	}
	if i.Column != "" {
		where += " " + i.Column
	}
	return where + ": " + strings.NewReplacer("{detail}", i.Detail, "{column}", i.Column).Replace(texts[i.Code])
}

// Write writes the report: the counts of each file, the columns nobody knows, every problem and every skipped row in the order of the files.
func (r *Report) Write(out io.Writer) error {
	var b strings.Builder
	for _, f := range []struct {
		name string
		c    *Counts
	}{{FileModules, r.Modules}, {FileOfferings, r.Offerings}} {
		if f.c != nil {
			fmt.Fprintf(&b, "%s: %d rows, new %d, already there %d, errors %d\n", f.name, f.c.Rows, f.c.Created, f.c.Existing, f.c.Errors)
		}
	}
	if len(r.Ignored) > 0 {
		fmt.Fprintf(&b, "unknown columns, skipped: %s\n", strings.Join(r.Ignored, ", "))
	}
	for _, i := range r.Issues {
		b.WriteString(i.String() + "\n")
	}
	_, err := io.WriteString(out, b.String())
	return err
}
