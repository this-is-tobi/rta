package plugin

// LoginProgram is the program whose own login a call of namespace's plugin can
// be made with, and the input that login fills. Both are empty for a plugin
// that has none.
//
// **A table of rta's, and closed.** Neither a plugin's declaration nor the
// operator's file can add to it: a plugin that named the program would be one
// that has the host run something on this machine, and a line of a file that
// named it would make whoever writes the file the one who chooses. What is
// here is read by the host, which runs it (internal/login), and by the
// sentence that tells a person where a credential goes (CredentialSources).
func LoginProgram(namespace string) (program, input string) {
	switch namespace {
	case "github":
		return "gh", "token"
	case "gitlab":
		return "glab", "token"
	}
	return "", ""
}

// LoginPlugins is the namespaces LoginProgram has a program for, sorted.
func LoginPlugins() []string { return []string{"github", "gitlab"} }
