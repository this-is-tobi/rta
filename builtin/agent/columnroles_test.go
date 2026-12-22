package agent

import (
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// roles is what a table says of its columns: the one a row is read by, and
// the one a program keys it on ("" when none is declared).
func roles(t view.Table) (title, id string) {
	title = t.Columns[t.TitleColumn()].Name
	for _, c := range t.Columns {
		if c.Role == view.RoleID {
			id = c.Name
		}
	}
	return title, id
}

func logColumnsTable(terse, detail bool) view.Table {
	var t view.Table
	for _, c := range logColumns(nil, terse, detail) {
		t.Columns = append(t.Columns, c.Column)
	}
	return t
}

// A list drawn as blocks on a narrow terminal is headed by its title, with
// its id muted beside it. Left to the first column, the queue was headed by
// a request's id, the log and a session's timeline by the time of day, and
// the sessions list by a session id: none of them what a person looks for.
func TestTheAgentListsSayWhatARowIsReadByAndKeyedOn(t *testing.T) {
	for name, c := range map[string]struct {
		table     view.Table
		title, id string
	}{
		"queue":        {pendingTable(plugin.SurfaceCLI, nil, nil, false), "Capability", "ID"},
		"log":          {logColumnsTable(true, false), "capability", "seq"},
		"log, whole":   {logColumnsTable(false, true), "capability", "seq"},
		"sessions":     {sessionTable(nil, nil, projectNames{}, nil, nil, time.Now(), false), "Project", "Session"},
		"a session":    {timeline(plugin.SurfaceCLI, activity.Session{}, timelineOf{}, time.Now()), "Subject", "Call"},
		"a session, d": {timeline(plugin.SurfaceCLI, activity.Session{}, timelineOf{detail: true}, time.Now()), "Subject", "Call"},
	} {
		title, id := roles(c.table)
		if title != c.title || id != c.id {
			t.Errorf("%s: titled by %q and keyed on %q, want %q and %q", name, title, id, c.title, c.id)
		}
	}
}
