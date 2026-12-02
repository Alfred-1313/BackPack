package cli

import (
	"github.com/backpack/backpack/internal/manage/host"
)

func runNetwork(args []string) Result {
	if len(args) == 2 && args[0] == "icmp" && args[1] == "status" {
		enabled, err := host.ICMPEchoReplies()
		if err != nil {
			return fail(CodeFailed, "%v\n", err)
		}
		return icmpResult(enabled)
	}
	if len(args) == 3 && args[0] == "icmp" && args[1] == "apply" {
		enabled, err := host.ParseICMPEchoToken(args[2])
		if err != nil {
			return fail(CodeUsage, "%v\n", err)
		}
		actual, err := host.SetICMPEchoReplies(enabled)
		if err != nil {
			return fail(CodeFailed, "%v\n", err)
		}
		return icmpResult(actual)
	}
	return fail(CodeUsage, "use backpack network icmp status or backpack network icmp apply '<token>'\n")
}
func icmpResult(enabled bool) Result {
	state := "disabled"
	if enabled {
		state = "enabled"
	}
	return ok("IPv4 ping replies: " + state + ".\nApplies to this server until reboot.\n")
}
