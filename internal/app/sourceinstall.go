package app

import "strings"

// ReleaseInstallURL is the published installer script attached to the latest
// signed GitHub release. Using it installs the prebuilt release binary without
// requiring git or a Go/C build toolchain on the destination server.
const ReleaseInstallURL = SourceURL + "/releases/latest/download/install.sh"

// SourceInstallCommand installs the latest signed BackPack release on a server.
// Run it on the destination server as root, with bash and curl or wget available.
func SourceInstallCommand(args ...string) string {
	return sourceInstall("", args)
}

// SourceInstallAnyTLSCommand equips a fresh Kharej server with sing-box.
func SourceInstallAnyTLSCommand(link string) string {
	return sourceInstall(" BP_HELPERS=anytls", []string{"link", "apply", link})
}

// SourceInstallHTTPSCommand equips a fresh Kharej server with NaiveProxy and Xray.
func SourceInstallHTTPSCommand(link string) string {
	return sourceInstall(" BP_HELPERS=naive,xray", []string{"link", "apply", link})
}

// SourceInstallGostCommand equips the peer with the selected GOST helper.
func SourceInstallGostCommand(link string, version int) string {
	helper := "gost"
	if version == 2 {
		helper = "gost-v2"
	}
	return sourceInstall(" BP_HELPERS="+helper, []string{"link", "apply", link})
}

// SourceInstallTestCommand equips a fresh peer for a paired Connection Test.
func SourceInstallTestCommand(link string) string {
	return sourceInstall(" BP_HELPERS=gost,anytls,gost-v2", []string{"link", "apply", link})
}

func SourceInstallVortexL2Command(link string) string {
	return sourceInstall(" BP_HELPERS=vortexl2", []string{"link", "apply", link})
}

func SourceInstallGretapCommand(link string) string {
	return sourceInstall(" BP_HELPERS=gretap", []string{"link", "apply", link})
}

func SourceInstallCPTunnelCommand(link string) string {
	return sourceInstall(" BP_HELPERS=cptunnel,xray", []string{"link", "apply", link})
}

func sourceInstall(helpers string, args []string) string {
	command := `(umask 077; dir=$(mktemp -d) || exit 1; trap 'rm -rf -- "$dir"' EXIT; ` +
		`u="${BP_INSTALL_URL:-` + ReleaseInstallURL + `}"; ` +
		`if command -v curl >/dev/null 2>&1; then curl -fsSL "$u" -o "$dir/install.sh"; ` +
		`elif command -v wget >/dev/null 2>&1; then wget -qO "$dir/install.sh" "$u"; ` +
		`else echo 'curl or wget is required' >&2; exit 1; fi &&` +
		helpers + ` bash "$dir/install.sh"`
	for _, arg := range args {
		command += " '" + strings.ReplaceAll(arg, "'", "'\"'\"'") + "'"
	}
	return command + ")"
}
