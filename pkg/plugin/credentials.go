package plugin

import "strings"

// CredentialSources names where this call reads its credential input from,
// for a refusal that has to say where one goes: the variable the host reads,
// the setting, the login of a program that holds one, and the reference a
// profile states under secrets:. capability is the calling capability's ID,
// whose namespace the variable is under.
//
// **The variable is the profile's own while a profile is in play.** The host
// reads RTA_PROFILE_<PROFILE>_<INPUT> for one (ProfileEnvVar) and
// RTA_<NS>_<INPUT> not at all, since Resolve switches the namespace-wide layer
// off whenever a profile is active, so a refusal naming the latter sent its
// reader to export a variable the call never reads. A labelled instance,
// profile/label, has no variable: the host derives none for one, since a
// spelling like that could be forged by naming another profile carefully, and
// its credential comes from secrets: alone. Neither has a connection typed for
// one call (AdHocProfile), whose credential is typed with it or named beside it.
//
// **The login is named to a person with no profile, and to nobody else.** That is
// the one call it can fill (LoginProgram): an agent told of it would have its
// operator run a command that changes nothing for its calls, and a profile
// states its own credential.
//
// Lifted from the one plugin that had this right. Six others named a variable
// the call does not read.
func CredentialSources(req Request, capability, input string) string {
	sf := req.Surface()
	profile := req.Profile()
	switch {
	case profile == "":
		login := ""
		ns := Namespace(capability)
		if program, fills := LoginProgram(ns); program != "" && fills == input && (sf == SurfaceCLI || sf == SurfaceTUI) {
			login = ", " + program + "'s login (`rta login " + ns + "`)"
		}
		return "$" + LocalEnvVar(capability, input) + " or " + sf.SettingName(input) + login +
			", or a reference in the `secrets:` of a profile"
	case profile == AdHocProfile && sf == SurfaceCLI:
		return "`--secret " + input + "=<reference>` or " + sf.SettingName(input)
	case profile == AdHocProfile:
		return sf.SettingName(input) + ", or a reference in the connection that was typed for it"
	case strings.Contains(profile, "/"):
		return sf.SettingName(input) + ", or a reference in the `secrets:` of profile " + profile
	}
	return "$" + ProfileEnvVar(profile, input) + " or " + sf.SettingName(input) +
		", or a reference in the `secrets:` of profile " + profile
}
