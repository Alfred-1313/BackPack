"""Run only the pinned VortexL2 L2TPv3 provisioning methods."""

import json
import shlex
import subprocess
import sys
from types import ModuleType, SimpleNamespace


def main():
    request = json.load(sys.stdin)
    core = ModuleType("vortexl2_tunnel")
    sys.modules[core.__name__] = core
    exec(compile(request["Source"], "vortexl2/tunnel.py", "exec"), core.__dict__)

    def run_ip(command, check=False):
        # VortexL2 normally uses a shell and Linux chooses the interface name.
        # Keep command arguments separate and assign BackPack's managed name.
        args = shlex.split(command)
        if args[:2] != ["ip", "l2tp"]:
            raise ValueError("expected an L2TP command")
        if args[:4] == ["ip", "l2tp", "add", "session"]:
            args.extend(["name", request["Interface"]])
        result = subprocess.run(args, capture_output=True, text=True, timeout=8)
        return core.CommandResult(result.returncode == 0, result.stdout.strip(),
                                  result.stderr.strip(), result.returncode)

    core.run_command = run_ip
    ids = {"tunnel_id": request["TunnelID"], "peer_tunnel_id": request["PeerTunnelID"],
           "session_id": request["SessionID"], "peer_session_id": request["PeerSessionID"]}
    config = SimpleNamespace(local_ip=request["Local"], remote_ip=request["Remote"],
                             encap_type="ip", get_tunnel_ids=lambda: ids, **ids)
    manager = core.TunnelManager(config)
    if request["Object"] == "tunnel":
        ok, message = manager.create_tunnel()
    else:
        ok, message = manager.create_session()
    if not ok:
        sys.exit(message)


try:
    main()
except (OSError, ValueError, subprocess.TimeoutExpired) as error:
    sys.exit(str(error))
