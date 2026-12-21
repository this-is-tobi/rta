package plans

import (
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/textclean"
)

// longestName is how much of a name from a payload is kept. A model's name or
// a bucket's id is a few words; a status line has one row to share.
const longestName = 64

// FromClaude reads the JSON Claude Code hands its status line command.
//
// rate_limits is there only for claude.ai Pro, Max and Ultra subscribers (and
// behind a gateway that sets a spend limit), only after the session's first
// answer, and each window only until it resets: a payload without it is an
// ordinary one, read with no windows.
func FromClaude(payload []byte) (Reading, bool) {
	var doc struct {
		Session string `json:"session_id"`
		Model   *struct {
			ID      string `json:"id"`
			Display string `json:"display_name"`
		} `json:"model"`
		Cost struct {
			Total *float64 `json:"total_cost_usd"`
		} `json:"cost"`
		Context struct {
			Used *float64 `json:"used_percentage"`
		} `json:"context_window"`
		Limits struct {
			FiveHour *claudeWindow `json:"five_hour"`
			SevenDay *claudeWindow `json:"seven_day"`
			Spend    *claudeWindow `json:"spend_limit"`
		} `json:"rate_limits"`
	}
	if json.Unmarshal(payload, &doc) != nil {
		return Reading{}, false
	}
	r := Reading{Session: doc.Session, Context: doc.Context.Used, Cost: doc.Cost.Total}
	if doc.Model != nil {
		r.Model = name(doc.Model.Display)
		if r.Model == "" {
			r.Model = name(doc.Model.ID)
		}
	}
	for _, w := range []struct {
		name, label string
		got         *claudeWindow
	}{
		{"five_hour", "5h", doc.Limits.FiveHour},
		{"seven_day", "week", doc.Limits.SevenDay},
		{"spend_limit", "spend", doc.Limits.Spend},
	} {
		if w.got == nil || w.got.Used == nil {
			continue
		}
		window := Window{Name: w.name, Label: w.label, Used: w.got.Used}
		if w.got.Resets != nil && *w.got.Resets > 0 {
			window.Resets = time.Unix(int64(*w.got.Resets), 0)
		}
		r.Windows = append(r.Windows, window)
	}
	return r, true
}

type claudeWindow struct {
	Used *float64 `json:"used_percentage"`
	// Epoch seconds; read as a float so that a fraction does not fail the
	// whole payload.
	Resets *float64 `json:"resets_at"`
}

// FromAntigravity reads the JSON Antigravity's CLI hands its status line
// command.
//
// Its quota is what is left, per bucket (remaining_fraction, or
// remaining_amount for one counted in units), where every other figure here
// is what is used: a fraction left becomes the share used, so that a bar
// fills the same way whichever CLI drew it. The payload also carries the
// account's email address, which is never read.
func FromAntigravity(payload []byte) (Reading, bool) {
	var doc struct {
		Session      string `json:"session_id"`
		Conversation string `json:"conversation_id"`
		Model        *struct {
			ID      string `json:"id"`
			Display string `json:"display_name"`
		} `json:"model"`
		Cwd     string `json:"cwd"`
		Context struct {
			Used *float64 `json:"used_percentage"`
			In   *int64   `json:"total_input_tokens"`
			Out  *int64   `json:"total_output_tokens"`
		} `json:"context_window"`
		Quota map[string]struct {
			Fraction *float64 `json:"remaining_fraction"`
			Amount   *float64 `json:"remaining_amount"`
			Resets   string   `json:"reset_time"`
			// Optional, and its type is not documented: only a literal true
			// turns a bucket off.
			Disabled any `json:"disabled"`
		} `json:"quota"`
		Tier  string `json:"plan_tier"`
		Width int    `json:"terminal_width"`
		Cost  struct {
			Total *float64 `json:"total_usd"`
		} `json:"cost"`
	}
	if json.Unmarshal(payload, &doc) != nil {
		return Reading{}, false
	}
	r := Reading{Session: doc.Conversation, Context: doc.Context.Used, Cost: doc.Cost.Total,
		Width: doc.Width, Plan: name(doc.Tier), In: doc.Context.In, Out: doc.Context.Out, Cwd: doc.Cwd}
	if r.Session == "" {
		r.Session = doc.Session
	}
	if doc.Model != nil {
		r.Model = name(doc.Model.Display)
		if r.Model == "" {
			r.Model = name(doc.Model.ID)
		}
	}
	ids := make([]string, 0, len(doc.Quota))
	for id := range doc.Quota {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		b := doc.Quota[id]
		if b.Disabled == true {
			continue
		}
		w := Window{Name: name(id), Label: bucketLabel(name(id))}
		switch {
		case b.Fraction != nil:
			used := (1 - *b.Fraction) * 100
			w.Used = &used
		case b.Amount != nil:
			w.Left = b.Amount
		default:
			continue
		}
		if t, err := time.Parse(time.RFC3339, b.Resets); err == nil {
			w.Resets = t
		}
		r.Windows = append(r.Windows, w)
	}
	return r, true
}

// bucketLabel is a bucket's id without the product word before its first
// dash: "gemini-weekly" is printed "weekly", beside the CLI's name already.
func bucketLabel(id string) string {
	if _, rest, ok := strings.Cut(id, "-"); ok && strings.TrimSpace(rest) != "" {
		return strings.TrimSpace(rest)
	}
	return id
}

// name is s made safe to print in a terminal and cut to a status line's
// share: a payload's strings are the CLI's to choose, and an escape sequence
// in a model's name would be acted on by the terminal drawing the line. Its
// runs of white space are one space each: the terminal cleaning keeps a
// newline and a tab, which in a status line print a second row or take more
// columns than were counted.
func name(s string) string {
	s = strings.Join(strings.Fields(textclean.Terminal(s)), " ")
	if r := []rune(s); len(r) > longestName {
		s = string(r[:longestName])
	}
	return s
}
