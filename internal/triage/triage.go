// Package triage decides whether the steward needs to see a batch of new
// messages before it is woken. It is a cost layer, never a correctness one:
// when judgement is unavailable the batch is passed through untouched.
package triage

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/nightgopher/easyagent/internal/systemone"
)

// Threshold is a suggested policy threshold. Decide does not apply it: callers
// must explicitly decide whether a low-probability batch can be suppressed.
const Threshold = 0.35

// Category is a coarse kind of message, used to pre-label the batch for the
// steward. The steward still decides what to do with it.
type Category string

const (
	CategoryWork     Category = "work"
	CategoryApproval Category = "approval"
	CategoryQuestion Category = "question"
	CategoryRoutine  Category = "routine"
	CategoryUnknown  Category = "unknown"
)

// categories is the choice set sent to the model. Keys are the answer values;
// the descriptions are what the model classifies against.
var categories = map[string]string{
	string(CategoryWork):     "work items: tasks, progress, code, documents, things to do",
	string(CategoryApproval): "needs a decision or signature from the owner: contracts, money, hiring, commitments",
	string(CategoryQuestion): "someone is asking the owner a question and is waiting",
	string(CategoryRoutine):  "routine traffic: notifications, group announcements, bot broadcasts, FYI, marketing",
}

// Message is one new message as the watchdog saw it.
type Message struct {
	From    string
	Chat    string
	Content string
}

// Decision is the outcome for one batch.
type Decision struct {
	// Wake is true when the steward should be woken for this batch.
	Wake bool
	// NeedsOwner is the model's probability that the batch needs attention.
	NeedsOwner float64
	// Category is the pre-label handed to the steward with the messages.
	Category Category
	// Confidence is the probability of the chosen category.
	Confidence float64
	// Skipped records that the batch was deliberately not passed on.
	Skipped bool
	// Reason is set when the model could not be consulted.
	Reason string
}

// Judge consults the model about one batch. A nil judge, a missing endpoint or
// any error yields Wake=true: the batch goes to the steward as it would have
// without triage.
type Judge struct {
	Client *systemone.Client
	Log    *slog.Logger
}

func (j Judge) enabled() bool {
	return j.Client != nil && strings.TrimSpace(j.Client.BaseURL) != ""
}

// Decide triages one batch. It never returns an error: an unusable judgement
// is a pass-through with a reason attached.
func (j Judge) Decide(ctx context.Context, msgs []Message) Decision {
	if len(msgs) == 0 {
		return Decision{Wake: true, Category: CategoryUnknown, Reason: "empty batch"}
	}
	if !j.enabled() {
		return Decision{Wake: true, Category: CategoryUnknown, Reason: "triage not configured"}
	}
	out, err := j.Client.Judge(ctx, systemone.Request{
		State:     state(msgs),
		Questions: questions(),
	})
	if err != nil {
		// Quota spent, timeout, bad response: all the same to the caller.
		return Decision{Wake: true, Category: CategoryUnknown, Reason: describe(err)}
	}
	need := out.Answers["needs_owner"]
	kind := out.Answers["category"]
	d := Decision{
		NeedsOwner: need.Noul,
		Category:   Category(kind.Choice),
		Confidence: kind.Probabilities[kind.Choice],
	}
	if _, known := categories[string(d.Category)]; !known || d.Category == "" {
		d.Category = CategoryUnknown
	}
	// Classification is advisory. The caller owns any suppression policy.
	d.Wake = true
	return d
}

// state is what the model reads. It carries only what the steward would read
// too, and no identifiers beyond display names.
func state(msgs []Message) map[string]any {
	items := make([]map[string]string, 0, len(msgs))
	for _, m := range msgs {
		content := strings.TrimSpace(m.Content)
		if len(content) > 2000 {
			content = content[:2000] + "…"
		}
		items = append(items, map[string]string{"from": m.From, "chat": m.Chat, "content": content})
	}
	return map[string]any{"messages": items}
}

func questions() map[string]systemone.Question {
	return map[string]systemone.Question{
		"needs_owner": {
			Type: "noul",
			Instructions: "Do these messages need the owner's attention or a reply? Answer no for " +
				"notifications, broadcasts and messages that need no action; answer yes when " +
				"something is asked, decided, signed or owed.",
		},
		"category": {
			Type:         "choice",
			Instructions: "Which kind best describes these messages?",
			Criteria:     categories,
		},
	}
}

func (j Judge) log(msg string, args ...any) {
	if j.Log != nil {
		j.Log.Info(msg, args...)
	}
}

// describe keeps the class of failure and drops the detail. A transport error
// can carry the endpoint URL; none of that belongs in a watchdog log line.
func describe(err error) string {
	var httpErr *systemone.HTTPError
	if errors.As(err, &httpErr) {
		return httpErr.Error()
	}
	return "triage unavailable: request failed"
}
