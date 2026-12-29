package pkg

import (
	"context"
	"sort"
	"strings"

	"github.com/this-is-tobi/rta/pkg/view"
)

// outdated is one row of the answer: a package a manager knows is behind.
type outdated struct {
	Manager string
	Name    string
	Current string
	Latest  string
	// Target is what the manager's upgrade argv takes when that is not
	// Name. Only go sets it: the row names the binary, since that is what
	// somebody sees on $PATH and what pkg.upgrade takes, and `go install`
	// wants the package path the binary was built from.
	Target string
	// Broken is why the manager could not read this package, for a row that
	// says so in place of its versions, beside the ones it did read. Only
	// pipx sets it: it lists the venvs it can read and exits 1 over one it
	// cannot, and failing the whole manager for that hid what the others
	// have behind.
	Broken string
	// Pinned is the version the person holds the package at, which its manager
	// lists as behind and will not upgrade. Only brew sets it.
	Pinned string
}

// manager is one package manager this built-in can read and drive.
//
// A value rather than an interface, so that adding one is filling in five
// fields in a new file — the extendability the design is judged on — and so
// the list in managers() is the whole inventory, readable in one place.
type manager struct {
	name string
	// bin is the executable whose presence on $PATH means the manager is
	// installed. Detection is the only place this package looks up $PATH.
	bin string
	// root says the upgrade must run as root. rta never escalates; it
	// prints the command and refuses when it is not root itself.
	root bool
	// list asks the manager what is behind. A manager that cannot answer
	// alone asks a fixed public registry with names taken from its own
	// installed list — never from a caller.
	list func(ctx context.Context, c *registryClient) ([]outdated, *view.Error)
	// upgrade is the argv that brings one package (or, with "", everything
	// the manager has behind) up to date. nil for "" means the manager has
	// no whole-set upgrade and a package must be named.
	upgrade func(pkg string) []string
	// version is the argv that prints the manager's version, when it is
	// not `<bin> --version`. Only go spells it differently.
	version []string
	// note is the one line the outdated table says under the manager's
	// name when something about it needs saying — that it needs root, or
	// that it cannot upgrade everything at once.
	note string
	// ownedByOS says why the manager found at path belongs to the operating
	// system rather than to the person, and "" when it does not: such a
	// manager is not asked what is behind, nor upgraded, and pkg.managers
	// says why. nil for every manager but gem (see gemManager).
	ownedByOS func(path string) string
}

// osOwned is why the manager found at path is the operating system's, or "".
func (m manager) osOwned(path string) string {
	if m.ownedByOS == nil {
		return ""
	}
	return m.ownedByOS(path)
}

// managers is the inventory, in the order the table shows them: the OS's own
// first, then the general ones, then the language-level globals.
func managers() []manager {
	return []manager{
		brewManager(), aptManager(), dnfManager(), apkManager(), pacmanManager(),
		miseManager(),
		pipxManager(), uvManager(), npmManager(), bunManager(), cargoManager(), gemManager(), goManager(),
	}
}

// managerKeywords find what pkg says of the managers by the command somebody has
// in mind, `brew outdated` before "outdated packages": the ones most machines have.
// A name can be the start of another word, `go` of a few dozen, so they are not all
// here.
var managerKeywords = []string{"brew", "apt", "npm"}

// detected is every manager whose binary is on $PATH and is the person's, in
// inventory order.
func detected() []manager {
	var out []manager
	for _, m := range managers() {
		if p, err := lookPath(m.bin); err == nil && m.osOwned(p) == "" {
			out = append(out, m)
		}
	}
	return out
}

func managerByName(name string) (manager, bool) {
	for _, m := range managers() {
		if m.name == name {
			return m, true
		}
	}
	return manager{}, false
}

func managerNames() []string {
	ms := detected()
	out := make([]string, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.name)
	}
	return out
}

// upgradeCommand renders the argv a person would type, for the table and
// for the refusal that prints it instead of running it.
func upgradeCommand(m manager, pkg string) string {
	argv := m.upgrade(pkg)
	if argv == nil {
		return ""
	}
	cmd := strings.Join(argv, " ")
	if m.root {
		cmd = "sudo " + cmd
	}
	return cmd
}

// sortOutdated keeps the table stable across runs: by manager in inventory
// order, then by name.
func sortOutdated(rows []outdated) {
	order := map[string]int{}
	for i, m := range managers() {
		order[m.name] = i
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if order[rows[i].Manager] != order[rows[j].Manager] {
			return order[rows[i].Manager] < order[rows[j].Manager]
		}
		return rows[i].Name < rows[j].Name
	})
}
