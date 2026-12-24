package view

import (
	"cmp"
	"path"
	"regexp"
	"strings"
)

// syntaxWord is what a language is named by. Held to a grammar because the word is
// written where another character would say something else: after the opening of a
// fenced code block, in the line over a result.
var syntaxWord = regexp.MustCompile(`^[a-z][a-z0-9+#._-]{0,31}$`)

// SyntaxOK reports whether word can name the language a text is written in
// (Text.Syntax, Pair.Syntax): lower case, and one word. Whether a host draws that
// language is the host's to know, and one it does not know is drawn plain.
func SyntaxOK(word string) bool { return syntaxWord.MatchString(word) }

// TextOf is body as the text a file called name holds: markdown, a text in the syntax
// the name says it is in or, for a name that says nothing, the text itself, or a plain
// one. For an answer that is a file's content.
func TextOf(name, body string) Text {
	if ext := strings.ToLower(path.Ext(name)); ext == ".md" || ext == ".markdown" {
		return Text{Body: body, Markdown: true}
	}
	return Text{Body: body, Syntax: cmp.Or(SyntaxOf(name), SyntaxIn(body))}
}

// SyntaxOf is the word for the language a file called name is written in, by the end of
// its name or, for one that is known by it, the whole. "" for a name that says nothing.
// name may be a path, with slashes.
func SyntaxOf(name string) string {
	base := strings.ToLower(path.Base(name))
	if word, ok := syntaxByName[base]; ok {
		return word
	}
	end := path.Ext(base)
	if word, ok := syntaxByEnd[end]; ok {
		return word
	}
	// One for each environment.
	switch {
	case end == ".md":
	case strings.HasPrefix(base, "dockerfile."):
		return "dockerfile"
	case strings.HasPrefix(base, ".env."):
		return "env"
	}
	return ""
}

var syntaxByName = map[string]string{
	"dockerfile": "dockerfile", "containerfile": "dockerfile",
	".env":       "env",
	".gitignore": "gitignore", ".dockerignore": "gitignore", ".helmignore": "gitignore", ".npmignore": "gitignore",
	".gitconfig": "ini", ".gitmodules": "ini", ".editorconfig": "ini", ".npmrc": "ini",
	".bashrc": "shell", ".bash_profile": "shell", ".profile": "shell", ".zshrc": "shell", ".zshenv": "shell", ".envrc": "shell",
}

var syntaxByEnd = map[string]string{
	".json": "json", ".jsonc": "json", ".json5": "json", ".ndjson": "json", ".jsonl": "json", ".webmanifest": "json",
	".yaml": "yaml", ".yml": "yaml", ".toml": "toml", ".properties": "properties", ".env": "env",
	".ini": "ini", ".cfg": "ini", ".conf": "ini", ".service": "ini", ".timer": "ini", ".socket": "ini", ".desktop": "ini",
	".tf": "hcl", ".tfvars": "hcl", ".hcl": "hcl", ".dockerfile": "dockerfile",
	".sh": "shell", ".bash": "shell", ".zsh": "shell", ".sql": "sql", ".diff": "diff", ".patch": "diff", ".log": "log",
	".xml": "xml", ".xsd": "xml", ".xsl": "xml", ".plist": "xml", ".html": "html", ".htm": "html", ".xhtml": "html",
	".go": "go", ".py": "python", ".pyi": "python", ".rs": "rust", ".java": "java", ".kt": "kotlin", ".cs": "csharp",
	".js": "javascript", ".mjs": "javascript", ".cjs": "javascript", ".jsx": "javascript", ".ts": "typescript", ".mts": "typescript", ".tsx": "typescript",
	".c": "c", ".h": "c", ".cc": "cpp", ".cpp": "cpp", ".hpp": "cpp",
}
