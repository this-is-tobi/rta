package config

// The config file's JSON Schema, served by `rta config schema` so an editor
// can complete and explain the file instead of the operator round-tripping
// through `rta doctor` for every typo.
//
// Hand-built beside the structs rather than generated from them, because the
// generation that matters — descriptions a person reads in a hover — does not
// live in struct tags, and a go:generate step extracting doc comments is a
// build dependency this repo does not otherwise carry. What keeps it honest
// is the same arrangement that keeps profileKeys honest: schema_test.go walks
// the structs' yaml tags and the claimed-keys maps against these properties
// in both directions, so a field added without a schema entry fails the next
// test run rather than silently completing to nothing.
//
// The schema states the *envelope*, deliberately: `plugins:` sections and
// `set:` overlays hold keys each plugin declares about itself, and `theme:`
// names internal/render/theme's fields — none of which this leaf package may
// know. Those stay open objects with a description saying who does know, and
// `rta doctor` remains the deep validator.

import (
	"slices"
	"strings"
)

// schemaPatterns, named once so a grammar stated here cannot drift from the
// code that enforces it.
var (
	// schemaPluginKey mirrors what registration and pluginconf accept: a
	// namespace, with an artifact pin for anything on $PATH.
	schemaPluginKey = `^[a-z][a-z0-9-]*(@[0-9a-f]+)?$`
	// schemaProfileKey adds the instance label a profile entry may carry —
	// `pg/analytics@pin` — which a top-level plugins: section may not: plugin
	// config is about the artifact, instances are about places, and places
	// live in profiles.
	schemaProfileKey = `^[a-z][a-z0-9-]*(/[a-z][a-z0-9-]*)?(@[0-9a-f]+)?$`
	schemaDuration   = `^([0-9]+(\.[0-9]+)?(ns|us|µs|μs|ms|s|m|h|d|w))+$`
	// schemaAllowance is hooks.plans.<cli>: a whole number and what it counts,
	// the grammar ParseAllowance reads, which also bounds the number.
	schemaAllowance = `^[0-9]+ (credits?|requests?)$`
	schemaColor     = `^#[0-9a-fA-F]{6}$`
	// schemaServer is logins.<plugin>[]: the name a program signs in to a server
	// under, a host in lower case and a port where it is not the usual one.
	schemaServer = `^[a-z0-9-]+(\.[a-z0-9-]+)*(:[0-9]+)?$`
)

// themeKeys are the palette slots a theme: block may name, in the order the
// palette lists them. The package that owns them is the render tree's theme,
// which this leaf does not import, so a test holds the two lists to one answer.
var themeKeys = []string{"primary", "accent", "muted", "faint", "label", "good", "warn", "bad", "inverse", "ink"}

// gradeModes are the values the top-level theme's `status:` takes, in the order
// they quiet the screen. Held to the palette's own answer by a test, for the
// reason themeKeys is.
var gradeModes = []string{"all", "alerts", "off"}

// statusThemeKeys are the slots only the operator's own named config file can
// state: the colours that mean ok, warn and failed, and the text of the two
// badges that say the last two. An environment's palette and a file nobody named
// are refused them (theme.Resolve), so a profile's theme: is not offered them.
// Held to the palette's own answer by a test, for the reason themeKeys is.
var statusThemeKeys = []string{"good", "warn", "bad", "inverse", "ink"}

// profileThemeKeys are the slots a profile's theme: may name.
func profileThemeKeys() []string {
	keys := make([]string, 0, len(themeKeys))
	for _, key := range themeKeys {
		if !slices.Contains(statusThemeKeys, key) {
			keys = append(keys, key)
		}
	}
	return keys
}

// schemaProfileRef is what a tile's profile: may say — a profile name, or
// name/instance — built from the loader's own name pattern rather than
// restated, so the two cannot drift, with the instance half spelled the way
// schemaProfileKey already spells it.
var schemaProfileRef = strings.TrimSuffix(profileName.String(), "$") + `(/[a-z][a-z0-9-]*)?$`

// Schema is the JSON Schema (draft 2020-12) for the config file.
func Schema() map[string]any {
	return map[string]any{
		"$schema": "https://json-schema.org/draft/2020-12/schema",
		"title":   "rta configuration",
		"description": "rta's config file. Zero config is a valid config: everything here is " +
			"optional, and rta works without the file existing at all.",
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"output": map[string]any{
				"description": "Default --output format when the flag is not given.",
				"type":        "string",
				"enum":        []any{"pretty", "json", "yaml", "csv", "md"},
			},
			"confine": map[string]any{
				"description": "strict holds each plugin on Linux to what it needs — " + strictReach + " — with " +
					"Landlock, and refuses to start a plugin where the kernel cannot. macOS confines " +
					"every plugin with its deny list either way.",
				"type": "string",
				"enum": []any{"strict"},
			},
			"kubeconfig": map[string]any{
				"description": "The kubeconfig files a plugin granted the kubeconfig need reads, merged in " +
					"this order as KUBECONFIG merges them. Unset, $KUBECONFIG where rta was started, " +
					"then ~/.kube/config. Ignored in a working-directory .rta.yaml.",
				"type":  "array",
				"items": map[string]any{"type": "string", "minLength": 1},
			},
			"dashboard": map[string]any{
				"description": "The TUI's landing screen. With nothing set it builds itself, " +
					"one tile per registered plugin, and plugins installed later still appear.",
				"type":                 "object",
				"additionalProperties": false,
				"properties":           withViews(dashboardFields()),
			},
			"hooks": map[string]any{
				"description": "How much rta keeps of what the AI CLIs report to the hooks " +
					"`rta hook install` puts into them, what those hooks say before a call, and how " +
					"the tokens those CLIs used are totalled and priced. " +
					"Ignored in a working-directory .rta.yaml.",
				"type":                 "object",
				"additionalProperties": false,
				"properties": map[string]any{
					"keep": map[string]any{
						"description": "How long a day of the record is kept (14d, 90d; from 1d to 3650d). Left out, 30 days.",
						"type":        "string",
						"pattern":     schemaDuration,
					},
					"max_mb": map[string]any{
						"description": "The most the record takes on disk, in megabytes; the oldest day goes first. Left out, 64.",
						"type":        "integer",
						"minimum":     1,
						"maximum":     MaxHooksMB,
					},
					"rules": map[string]any{
						"description": "What the hooks answer an AI CLI before a call. A rule that tells says so " +
							"— to you, the agent or both, as each rule says — and lets the call run; one that asks " +
							"puts the question in the CLI's own prompt. Every rule is off when left out.",
						"type":                 "object",
						"additionalProperties": false,
						"properties": map[string]any{
							RuleOfTwo: ruleSchema("Before a call that would send outward after the session took in "+
								"untrusted input, since you last let such a send through, and touched a secret. Asks "+
								"you, or tells you and the agent.", RuleOfTwo),
							RuleSecret: ruleSchema("Before a call, not to rta's server, that touches a secret: a "+
								"credential's file, a masked credential, a credential variable, a command that prints "+
								"one. Tells you, once a session for each.", RuleSecret),
							RuleDestructive: ruleSchema("Before a shell command that destroys what it cannot give "+
								"back: a forced push, a hard reset, a delete outside the project, a dropped table. "+
								"Tells you, each time.", RuleDestructive),
							RuleNudge: ruleSchema("Before a program rta has tools for, run directly — psql, "+
								"kubectl, gh: tells the agent which of rta's tools do it under your grants, once a "+
								"session for each program, where those tools are installed and rta's MCP server is "+
								"added to that CLI.", RuleNudge),
							RuleRTACommands: ruleSchema("Before a shell call to an rta command that decides what "+
								"agents may do — rta grant allow, rta kv set, rta plugin trust: tells you and the "+
								"agent that it is yours to run.", RuleRTACommands),
						},
					},
					"usage_keep": map[string]any{
						"description": "How long the totals of tokens the AI CLIs used are kept (400d; from 30d to " +
							"3650d). Longer than the record by default, since the CLIs prune their own history " +
							"and the totals are what outlives it. Left out, 400 days.",
						"type":    "string",
						"pattern": schemaDuration,
					},
					"plans": map[string]any{
						"description": "What your plans include each month, so that what you used can be told " +
							"as a share of it.",
						"type":                 "object",
						"additionalProperties": false,
						"properties": map[string]any{
							"copilot": map[string]any{
								"description": "Your Copilot plan's monthly allowance: `1000 credits`, or " +
									"`300 requests` on a plan that still counts premium requests. Left out, " +
									"no allowance is shown.",
								"type":    "string",
								"pattern": schemaAllowance,
							},
						},
					},
					"prices": map[string]any{
						"description": "What a model costs, in dollars per million tokens, by the name the AI CLI " +
							"writes for it. Replaces, or completes, the list prices rta carries, for a model it " +
							"has none for or a price that changed. A model you call with your own key is never " +
							"priced from rta's table, only from here. Counts only in your own config file: a " +
							"working-directory .rta.yaml may not state one.",
						"type":                 "object",
						"additionalProperties": priceSchema(),
					},
				},
			},
			"plugins": map[string]any{
				"description": "Each plugin's own settings, stated once instead of retyped per " +
					"invocation. The key is a namespace for a built-in and " +
					"namespace@digest for anything on $PATH. What the keys inside a " +
					"section mean is each plugin's declaration — `rta explain <ns>` " +
					"lists them, and `rta doctor` reports the ones nothing reads.",
				"type":                 "object",
				"propertyNames":        map[string]any{"pattern": schemaPluginKey},
				"additionalProperties": map[string]any{"type": "object"},
			},
			"logins": map[string]any{
				"description": "The servers your own calls of a plugin act on with the login " +
					"another program holds: gh's for github, glab's for gitlab. The key is " +
					"namespace@digest, the value the servers agreed to; the program is rta's " +
					"to know and is not stated. Never used for an agent, and counts only in " +
					"your own config file: a working-directory .rta.yaml may not state one.",
				"type":          "object",
				"propertyNames": map[string]any{"pattern": schemaPluginKey},
				"additionalProperties": map[string]any{
					"type":     "array",
					"minItems": 1,
					"items":    map[string]any{"type": "string", "pattern": schemaServer},
				},
			},
			"profiles": map[string]any{
				"description": "Named environments switched between with `rta use` or " +
					"--profile, and the unit an agent grant names.",
				"type":                 "object",
				"propertyNames":        map[string]any{"pattern": profileName.String()},
				"additionalProperties": map[string]any{"$ref": "#/$defs/profile"},
			},
			"theme": withGradeSetting(themeBlock("Overrides the built-in palette: "+strings.Join(themeKeys, ", ")+
				", each a #rrggbb string, and sets with `status` how much of the colour that grades is "+
				"drawn. A name or colour rta cannot use is left out and "+
				"reported by `rta doctor`; the rest apply. The status colours (good, warn, bad, "+
				"inverse, ink) and `status` count only in your own config file, and a file nobody named, such as a "+
				"./.rta.yaml in a repository, may state none of them, nor a text colour under 1.5:1 "+
				"against black or white.", append(slices.Clone(themeKeys), "status"))),
			"roles": map[string]any{
				"description": "Bundles `rta grant issue <role>` issues whole, under one passphrase: " +
					"grant lines in the grammar `rta grant allow` takes, and how long the grants last.",
				"type":                 "object",
				"additionalProperties": map[string]any{"$ref": "#/$defs/role"},
			},
		},
		"$defs": map[string]any{
			"role": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"required":             []any{"grants"},
				"properties": map[string]any{
					"grants": map[string]any{
						"description": "One grant per line: a target, an optional record, and --profile, " +
							"--ttl, --max-uses, --rate or --note. The agent is the session's.",
						"type":  "array",
						"items": map[string]any{"type": "string"},
					},
					"ttl": map[string]any{
						"description": "How long the role's grants last unless --ttl says: 8h, 12h (the default), at most 1d.",
						"type":        "string",
						"pattern":     schemaDuration,
					},
					"agent": map[string]any{
						"description": "Which agent `rta grant issue` issues this role to when --agent is not given. " +
							"Your config only; a policy file naming an agent is refused.",
						"type": "string",
					},
				},
			},
			"view": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"properties":           dashboardFields(),
			},
			"tile": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"required":             []any{"id"},
				"properties": map[string]any{
					"id": map[string]any{
						"description": "The capability this tile runs, e.g. note.list.",
						"type":        "string",
					},
					"with": map[string]any{
						"description": "Inputs for the run, keyed the way the capability " +
							"declares them.",
						"type": "object",
					},
					"profile": map[string]any{
						"description": "The connection this tile is about — a profile name, or " +
							"name/instance — whatever environment is switched on. Omitted, " +
							"the tile follows the switched-on environment.",
						"type":    "string",
						"pattern": schemaProfileRef,
					},
					"width":   widthSchema("this tile is", "its section's, then the screen's, then the terminal's"),
					"height":  heightSchema("this tile's box is", "its section's, then the screen's, then what it has to say"),
					"refresh": refreshSchema("this tile is re-run", "its section's, then the screen's, then its capability's"),
					"ask": map[string]any{
						"description": "Whether this tile only offers its capability: it never runs by itself, " +
							"and enter opens the form with what `with:` states already in it. For a capability " +
							"that has to be told something each time, such as http.get and its url. " +
							"`refresh:` does nothing beside it.",
						"type": "boolean",
					},
					"section": map[string]any{
						"description": "The group this tile is drawn in, under a header that folds. " +
							"Tiles that name the same section are drawn together, at the place of the " +
							"first of them. Left out, the tile is in none — unless it expanded into " +
							"several panels, which are then in a section of their own named " +
							"`<plugin> · <profile>`.",
						"type":      "string",
						"minLength": 1,
						"maxLength": MaxSectionName,
					},
				},
			},
			"section": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"properties": map[string]any{
					"collapsed": map[string]any{
						"description": "Whether the section starts folded to its one header row. " +
							"z and Z in the TUI fold and unfold for the session and write nothing.",
						"type": "boolean",
					},
					"width":   widthSchema("this section's tiles are", "the screen's"),
					"height":  heightSchema("this section's tiles' boxes are", "the screen's"),
					"refresh": refreshSchema("this section's tiles are re-run", "the screen's"),
				},
			},
			"profile": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"properties": map[string]any{
					"plugins": map[string]any{
						"description": "What this environment is: the connections, keyed the " +
							"way the top-level plugins: section is keyed — pinned " +
							"(pg@1a2b3c4d) for anything on $PATH, so a PATH impostor " +
							"cannot inherit the stated connection — plus an optional " +
							"instance label (pg/analytics@1a2b3c4d) when one " +
							"environment holds several connections to the same " +
							"plugin. A bare key is the default instance; a call " +
							"names a labeled one as --profile <name>/<instance>.",
						"type":                 "object",
						"propertyNames":        map[string]any{"pattern": schemaProfileKey},
						"additionalProperties": map[string]any{"$ref": "#/$defs/connection"},
					},
					"note": map[string]any{
						"description": "Why this environment exists — printed by `rta profile " +
							"list`, `rta use` and `rta doctor`.",
						"type": "string",
					},
					"ttl": map[string]any{
						"description": "How long an activation lasts by default (2h, 30m); " +
							"empty means no deadline. `rta use --for` overrides it.",
						"type":    "string",
						"pattern": schemaDuration,
					},
					"dashboard": map[string]any{
						"description": "The screens that belong to this environment: the name of one " +
							"of `dashboard: views:`, or a list of names — the first is drawn while this " +
							"profile is switched on, and V walks all of them (v walks them back), and only " +
							"them, while it is — " +
							"or the screen itself written here, with the keys a view has (tiles, add, hidden, " +
							"order, width, height, refresh, sections), addressed as a view named after this " +
							"profile. `default` is the `dashboard:` block, as a list entry. Left out, the " +
							"`dashboard:` block draws, and V and v walk every screen there is.",
						"oneOf": []any{
							map[string]any{"type": "string", "pattern": viewName.String()},
							map[string]any{
								"type":        "array",
								"minItems":    1,
								"uniqueItems": true,
								"items": map[string]any{
									"anyOf": []any{
										map[string]any{"type": "string", "pattern": viewName.String()},
										map[string]any{"const": DefaultView},
									},
								},
							},
							map[string]any{"$ref": "#/$defs/view"},
						},
					},
					"color": map[string]any{
						"description": "Marks this environment, so which one is switched on " +
							"is legible before the command runs: the colour of its badge, and " +
							"the primary colour (selection, titles, keys) of every screen drawn " +
							"while it is in force, unless its own theme states a primary. A " +
							"colour that is exactly one of the status colours, or under 1.5:1 " +
							"against black or white, is left out of the palette and the badge " +
							"keeps it, so a mark never reads as ok, warn or failed.",
						"type":    "string",
						"pattern": schemaColor,
					},
					"theme": themeBlock("Overrides the palette while this environment is in force: the "+
						"text colours of the top-level theme block, laid over it and over this "+
						"profile's color. The status colours (good, warn, bad, inverse, ink) are not an "+
						"environment's to state: they are set in your own config file. A name or "+
						"colour rta cannot use, a text colour under 1.5:1 against black or white, or "+
						"a primary that is a status colour, is left out and reported by `rta doctor`; "+
						"the rest apply.", profileThemeKeys()),
				},
			},
			"connection": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"properties": map[string]any{
					"set": map[string]any{
						"description": "Overlays the plugin's own configuration; keys are the " +
							"same Field.Config keys legal under plugins.<ns>.",
						"type": "object",
					},
					"only": map[string]any{
						"description": "Fences inputs to an allowlist: per config key, a list " +
							"of the values this connection reaches. A call whose value " +
							"for the input falls outside it is refused before anything " +
							"is dialled — unlike set:, which only supplies a default the " +
							"caller can override. A set: value must be in its own list.",
						"type": "object",
						"additionalProperties": map[string]any{
							"type":     "array",
							"minItems": 1,
							"items": map[string]any{
								"type": []string{"string", "integer", "number", "boolean"},
							},
						},
					},
					"secrets": map[string]any{
						"description": "Where each credential input's value comes from — a " +
							"reference, never a value: kv:<entry> for the local " +
							"store, kube:<secret>/<key> for a cluster Secret, " +
							"login:gh or login:glab for the login that program " +
							"holds for the connection's server.",
						"type": "object",
						"additionalProperties": map[string]any{
							"type":    "string",
							"pattern": `^((kv|kube):.+|login:(gh|glab))$`,
						},
					},
					"kube": map[string]any{
						"description": "Port-forward coordinate, context/namespace/kind/name:port. " +
							"The call runs through a forward the host raises and " +
							"tears down; kube: Secrets are read from its namespace.",
						"type":    "string",
						"pattern": `^[^/]+/[^/]+/[^/]+/[^/:]+:[0-9]+$`,
					},
					"ssh": map[string]any{
						"description": "Jump-host target, [user@]host[:port]/desthost:destport — " +
							"the head is an ~/.ssh/config alias or hostname. States " +
							"at most one of kube: and ssh:.",
						"type": "string",
					},
					"secrets-from": map[string]any{
						"description": "Which cluster and namespace kube: secret references are " +
							"read from, as context/namespace, for a connection that " +
							"reaches its service directly and opens no forward. With " +
							"kube: present the Secrets already come from its " +
							"namespace, so state at most one of the two.",
						"type":    "string",
						"pattern": `^[^/]+/[^/]+$`,
					},
					"tunnel-tls": map[string]any{
						"description": "The far side of this connection's forward terminates TLS " +
							"itself, so URL-role inputs are filled with https. A " +
							"statement about the destination, never the hop; the " +
							"certificate is still verified.",
						"type": "boolean",
					},
				},
			},
		},
	}
}

// themeBlock is the schema of a block of palette colours, which the top-level
// `theme:` states and so does each profile: one grammar, described once, so
// the two cannot disagree about which colours an editor completes. The names are
// the caller's, since a profile is not offered the status colours.
func themeBlock(description string, keys []string) map[string]any {
	return map[string]any{
		"description":          description,
		"type":                 "object",
		"propertyNames":        map[string]any{"enum": keys},
		"additionalProperties": map[string]any{"type": "string", "pattern": schemaColor},
	}
}

// withGradeSetting is the top-level theme block with `status`, the one entry of
// it that is a choice and not a colour. A profile's block does not have it: an
// environment may not decide how failures are drawn on the operator's screen.
func withGradeSetting(block map[string]any) map[string]any {
	block["properties"] = map[string]any{
		"status": map[string]any{
			"description": "How much of the colour that grades is drawn: the status words, usage " +
				"percentages, a tile's border by its worst grade and a folded section's marker. " +
				"`all` draws green, amber and red; `alerts` only amber and red, the ok grade plain; " +
				"`off` none, with every word, number and border still drawn. Selection, titles, " +
				"errors, a consent request waiting, the safety class of a call and a plugin's trust " +
				"words are not grades and keep their colour. NO_COLOR and --no-color still win.",
			"enum":    gradeModes,
			"default": "all",
		},
	}
	return block
}

// dashboardFields are the six keys of a dashboard arrangement, which the
// `dashboard:` block states and so does each of its views.
func dashboardFields() map[string]any {
	return map[string]any{
		"tiles": map[string]any{
			"description": "States the dashboard exactly, replacing the automatic " +
				"set; hidden and order are then not consulted. Only Read " +
				"capabilities run as tiles.",
			"type":  "array",
			"items": map[string]any{"$ref": "#/$defs/tile"},
		},
		"add": map[string]any{
			"description": "Tiles joined to the automatic set without freezing it: " +
				"a capability the automatic dashboard leaves out, or one " +
				"capability several times, each pinned to its own profile. " +
				"`rta dashboard add` writes an entry here.",
			"type":  "array",
			"items": map[string]any{"$ref": "#/$defs/tile"},
		},
		"hidden": map[string]any{
			"description": "What to leave off the screen: a capability ID hides an " +
				"automatic tile and every panel it expanded into; a tile key, " +
				"capability@profile or capability@profile/instance, hides that one " +
				"panel of an entry that expanded into several connections.",
			"type":  "array",
			"items": map[string]any{"type": "string"},
		},
		"order": map[string]any{
			"description": "Tile keys to place first, in this order — a capability " +
				"ID, or capability@profile for a pinned tile; anything not " +
				"named keeps its natural position after them.",
			"type":  "array",
			"items": map[string]any{"type": "string"},
		},
		"width":   widthSchema("every tile of this screen is", "each tile's own, from the terminal's width"),
		"height":  heightSchema("every tile's box on this screen is", "what each tile has to say"),
		"refresh": refreshSchema("every tile of this screen is re-run, unless its section or it says otherwise", "each capability's own"),
		"sections": map[string]any{
			"description": "How each section the tiles name starts out and how wide it draws, by " +
				"section name: `collapsed: true` opens it folded to its header row, `width`, `height` and `refresh` " +
				"are its tiles' own. An automatic group — the panels one entry expanded into — is " +
				"named `<plugin> · <profile>`. A name no tile is in is reported by `rta config check`.",
			"type":                 "object",
			"propertyNames":        map[string]any{"minLength": 1, "maxLength": MaxSectionName},
			"additionalProperties": map[string]any{"$ref": "#/$defs/section"},
		},
	}
}

// withViews is the dashboard block's keys with `views:`, the one key a view
// does not have: a view is a whole arrangement and holds no views.
func withViews(fields map[string]any) map[string]any {
	fields["views"] = map[string]any{
		"description": "Named dashboards, each a whole arrangement of its own with the same " +
			"keys, and a profile links them with `dashboard:` — the first drawn while that profile is " +
			"switched on, in place of this block, and V walking the rest. A view's tiles pin themselves to whichever " +
			"profiles they name, so one view can show every database of every environment.",
		"type":                 "object",
		"propertyNames":        map[string]any{"pattern": viewName.String(), "not": map[string]any{"const": DefaultView}},
		"additionalProperties": map[string]any{"$ref": "#/$defs/view"},
	}
	return fields
}

// ruleSchema is one rule under hooks.rules: what fires it, and the answers it
// takes (RuleAnswers).
func ruleSchema(description, name string) map[string]any {
	answers := make([]any, 0, 3)
	for _, a := range RuleAnswers(name) {
		answers = append(answers, a)
	}
	return map[string]any{"description": description, "type": "string", "enum": answers}
}

// priceSchema is one model's entry under hooks.prices: the five figures of
// Price, each a number of dollars per million tokens from 0 up, and no other
// key, so that a figure misspelled is said and not read as a price left out.
func priceSchema() map[string]any {
	figure := func(description string) map[string]any {
		return map[string]any{"description": description, "type": "number", "minimum": 0}
	}
	return map[string]any{
		"description":          "One model's price. An input or an output figure at least; one left out is not stated.",
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"input":          figure("Dollars per million input tokens that were neither read from nor written to the cache."),
			"output":         figure("Dollars per million tokens the model wrote, thinking included."),
			"cache_read":     figure("Dollars per million tokens read back from the cache."),
			"cache_write":    figure("Dollars per million tokens written to the cache, for the five-minute lifetime."),
			"cache_write_1h": figure("Dollars per million tokens written to the cache, for the one-hour lifetime."),
		},
	}
}

// refreshSchema is the one declaration of a `refresh:`, for a tile, a section and
// a screen alike: the same pattern, the same bound and the same sentence about
// what a value cannot do, since the key is meant to work the same wherever it is
// written.
func refreshSchema(what, inherits string) map[string]any {
	return map[string]any{
		"description": "How often " + what + " (30s, 5m, 1h; at most 24h). Left out, it is " + inherits +
			" — the nearest one wins. Never faster than the dashboard's own 5s tick, nor than a " +
			"pace the capability declared (eol.watch runs every 2h); a capability that reaches a " +
			"configured connection runs every 30s unless told.",
		"type":    "string",
		"pattern": schemaDuration,
	}
}

// widthSchema and heightSchema are the one declaration of `width:` and `height:`,
// for a tile, a section and a screen alike, as refreshSchema is of a pace: the same
// range and the same sentence about what a value is, since the keys are meant to
// work the same wherever they are written.
func widthSchema(what, inherits string) map[string]any {
	return map[string]any{
		"description": "How wide " + what + ", in twelfths of the screen: 12 is the whole row, 6 half, 4 a " +
			"third, 3 a quarter. Left out, it is " + inherits + " — the nearest one wins. A tile is never " +
			"drawn narrower than it can be read, so a width that does not fit a narrow terminal is read as the " +
			"least that does; one a section or the screen states yields to a tile that needs more room.",
		"type":    "integer",
		"minimum": 0,
		"maximum": GridTracks,
	}
}

func heightSchema(what, inherits string) map[string]any {
	return map[string]any{
		"description": "How tall " + what + ", in lines, borders included. Left out, it is " + inherits +
			" — the nearest one wins. A tile that states none is what it has to say, up to ten lines; one that " +
			"does is that tall whatever it says, held to the screen, and the tiles beside it keep theirs.",
		"type":    "integer",
		"minimum": 0,
		"maximum": MaxHeight,
	}
}

// strictReach is what a plugin reaches under `confine: strict`, as the schema
// says it.
const strictReach = "the system, a temporary directory of its own, its own binary, the tools on its PATH " +
	"outside the home directory and the credential locations `rta plugin access add` gave it"
