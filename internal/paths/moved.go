package paths

import "path/filepath"

// Moved is what a program has to be started with to find rta's files where this
// process does, as NAME=value: nothing on a machine where they are under the home
// directory, which any program is told. An AI client, launchd or cron passes on few
// of the variables a shell sets, and rta started without the one that moved its
// directory finds another, with nothing in it.
//
// Not the config in the working directory that nobody named (ConfigIsNamed): RTA_CONFIG
// is how a person says which one to believe, and the program would believe it.
func Moved() []string {
	home := Home()
	if home == "" {
		return nil
	}
	var moved []string
	for _, at := range []struct{ name, here, usual string }{
		{"RTA_DATA_DIR", Data(), filepath.Join(home, ".local", "share", "rta")},
		{"RTA_CONFIG", ConfigFile(), filepath.Join(home, ".config", "rta", "config.yaml")},
	} {
		if at.name == "RTA_CONFIG" && !ConfigIsNamed() {
			continue
		}
		if here, err := filepath.Abs(at.here); err == nil && here != at.usual {
			moved = append(moved, at.name+"="+here)
		}
	}
	return moved
}
