package tui

import (
	"cmp"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// Which question a tile asks, which is what it is known by.

// question is everything stated that the answer of a tile depends on: what it runs, with
// what, and against what. An answer is taken in by the tile that asks the question it
// answers, and a tile of the dashboard as it is resolved now takes over from the one that
// asked the same before (rebuildTiles).
//
// The tile's key was both of these once, and is neither. Two tiles of one capability that
// differ by their inputs have one key, so they took over each other's pause, timing and
// answer; and a profile edited in place keeps its name, so a tile about it went on
// showing the answer of the connection it no longer is.
type question struct {
	// tile is the capability, the profile the tile is pinned to and the inputs it runs
	// with (rawKey).
	tile string
	// nth tells apart the tiles that state all of that the same, the first being 0: an
	// entry written twice is two tiles, and each waits for its own run.
	nth int
	// page says it is a live page that asks and no tile (pageAsks).
	page bool
	// of is whose answer is asked for.
	of subject
}

// subject is whose answer an answer is.
type subject struct {
	// env is the environment the tile is about: the switched-on one for a tile that
	// follows it, where it states anything of the tile's plugin, and "" for every other,
	// which is an environment here as much as a name is (subjectOf).
	env string
	// conn is the connection the tile's profile, its own or the environment, holds for
	// the plugin: the stamp a grant for it is held to (profile.ConnStampFor), so that
	// what counts as a connection having moved is one rule for both. "" for a tile no
	// profile speaks of.
	//
	// Not the stamp a bind is held to (stamps.of), which moves with every line of the
	// profile and with every write to the store: a colour changed, or a key added for
	// something else, would empty every tile about the profile.
	conn string
	// section is the plugin's own section of the config, by the same kind of stamp
	// (profile.ValuesStamp): it says where the tile goes when no profile does, and the
	// rest of how it gets there when one does. "" for a plugin that has none.
	section string
}

// subjectOf is whose answer a run of c is that is pinned to a profile, or, pinned being
// "", that goes by the environment on, by what cfg states of the two.
//
// An environment that says nothing of c's plugin is not the one the run is about. What
// the base configuration answered is as wrong under prod as what staging did, and a tile
// that no environment speaks of is about the base configuration in all of them, so a
// switch says nothing of its answer. One that is not in cfg is taken at its word: there is
// nothing to run against, and what says so says it of that environment (awaitsBind).
func (m Model) subjectOf(c plugin.Capability, pinned, on string, cfg config.Config) subject {
	ns := plugin.Namespace(c.ID)
	if p, stated := cfg.Profiles[config.RefName(on)]; pinned != "" || !plugin.Profilable(c) || stated && !p.Covers(ns) {
		on = ""
	}
	section := m.configFor(c)
	return subject{
		env:     on,
		conn:    profile.ConnStampFor(cfg, cmp.Or(pinned, on), ns),
		section: profile.ValuesStamp(section.section, section.values),
	}
}

// ofAnyone is the question whoever is to answer it.
func (q question) ofAnyone() question {
	q.of = subject{}
	return q
}

// ask gives each tile the question it asks, under the environment that is switched on and
// the connections cfg states.
func (m Model) ask(tiles []tile, cfg config.Config) {
	twins := map[string]int{}
	for i := range tiles {
		t := &tiles[i]
		key := rawKey(*t)
		t.asks = question{tile: key, nth: twins[key], of: m.subjectOf(t.cap, t.profile, m.active, cfg)}
		twins[key]++
		if t.cap.Keep {
			t.keptAs = m.keptUnder(t.cap, t.asks, cfg)
		}
	}
}

// readStated is the config file as it stands, or, while it does not read, as it was when
// it last did.
//
// A file that does not read states no connection, which is not one having moved, nor an
// environment having lost the ones it had: a typo saved half-way through an edit is no
// reason to empty the tiles, or to take down the panels of an entry that is as many as the
// environment has connections. They are held against the file again once it reads.
func (m *Model) readStated() config.Config {
	if cfg, err := config.LoadFile(); err == nil {
		m.stated = &cfg
	}
	if m.stated == nil {
		return config.Config{}
	}
	return *m.stated
}

// takeOver is the tile going on from prev, which had the same capability, profile and
// inputs: with its run and its timing when it asked the same question, and with what it
// says as long as that is not taken for something else.
//
// The run and the timing are the question's. One about another environment, or about the
// connection as it was before an edit, says nothing of when this one was last asked. A
// tile that was never run is the exception, having nothing but the moment it was left
// until (deferSlowLaunches), which is about the launch and not about whom it asks.
//
// What it says goes on standing after a switch, dimmed and named as the previous
// environment's (keptFromAnother). An answer of this very environment, or of the profile
// the tile is pinned to, has no such name to go under once the connection or the plugin's
// section was edited, and is let go of. The last good answer behind it goes with the first
// thing the tile is told of what it is about now (returned.heldFor), being the answer to
// fall back on for as long as that is what it was, whatever else was edited or read again.
func (t *tile) takeOver(prev tile) {
	if prev.asks == t.asks || prev.lastFired.IsZero() {
		t.lastFired, t.storeOpen = prev.lastFired, prev.storeOpen
		t.inFlight, t.notBefore, t.failed = prev.inFlight, prev.notBefore, prev.failed
	}
	if prev.from.env == t.asks.of.env && prev.from != t.asks.of {
		return
	}
	t.view, t.err, t.from, t.refused = prev.view, prev.err, prev.from, prev.refused
	t.checkout, t.offer = prev.checkout, prev.offer
}
