package session

import "context"

// Asking the person: a workflow that needs a decision raises a Question and
// blocks its own goroutine until the front end answers. The window draws a
// dialog; the terminal draws a modal. What is asked — the words, the card,
// the list, which answer counts as yes — is decided here, once, so the two
// front ends cannot ask different questions about the same write.

// QuestionKind says how a Question is to be answered.
type QuestionKind int

const (
	// AskConfirm is OK/Cancel: OK is the yes.
	AskConfirm QuestionKind = iota
	// AskWrite is the gate in front of a firmware write. It is answered
	// with Question.Want — the device path the flasher asked about —
	// after a deliberate gesture: a two-second hold in the window, a
	// typed word in the terminal. Anything else is a cancel.
	AskWrite
	// AskInfo has one button that closes it; the answer does not matter.
	AskInfo
)

// CardRow is one label/value line of a card or list. Mid is a muted middle
// column ("9 of 12 tracks · new").
type CardRow struct{ Label, Mid, Value string }

// Question is one decision a workflow needs.
type Question struct {
	Kind QuestionKind
	// Title is the question itself; Body is prose under it.
	Title, Body string
	// Card is a block of label/value facts (which iPod, what a sync does).
	Card []CardRow
	// Items is a list of the things the answer acts on (albums to copy,
	// paths to delete); Total sums it up.
	Items []CardRow
	Total string
	// Note is the small print under everything; Plan is the long text
	// behind a "Show the plan" disclosure (the flasher's or the syncer's
	// own words).
	Note, Plan string
	// OK is the yes button's label ("Sync 7 albums", "Hold to write…").
	OK string
	// Only says there is nothing to agree to: the one button closes.
	Only bool
	// Danger marks a yes that deletes or overwrites.
	Danger bool
	// Want is AskWrite's answer: the exact device path.
	Want string
}

// Yes reports whether answer is the yes to q.
func (q *Question) Yes(answer string) bool {
	if q.Only || q.Kind == AskInfo {
		return false
	}
	if q.Kind == AskWrite {
		return answer != "" && answer == q.Want
	}
	return answer != ""
}

// YesAnswer is what a front end replies to say yes: Want for a write, a
// non-empty token otherwise.
func (q *Question) YesAnswer() string {
	if q.Kind == AskWrite {
		return q.Want
	}
	return "ok"
}

// Asker is the front end's half: show q, block until the person answers or
// ctx ends, and return the answer ("" is cancel). It is called on a job
// goroutine, never the UI's.
type Asker interface {
	Ask(ctx context.Context, q *Question) (string, error)
}

// AskFunc adapts a function to Asker.
type AskFunc func(ctx context.Context, q *Question) (string, error)

// Ask calls f.
func (f AskFunc) Ask(ctx context.Context, q *Question) (string, error) { return f(ctx, q) }
