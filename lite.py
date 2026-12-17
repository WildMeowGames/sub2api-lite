"""Build and run a single local Lite installation with Docker Compose."""
import os
from pathlib import Path
import secrets
import subprocess
import sys

ROOT = Path(__file__).resolve().parent
ENV = ROOT / ".env.lite.local"


def main():
    action = sys.argv[1:] or ["up"]
    if action not in (["up"], ["stop"], ["status"], ["init"]):
        raise SystemExit("Usage: python lite.py [up|stop|status|init]")
    if not ENV.exists():
        if action not in (["init"], ["up"]):
            raise SystemExit("Run python lite.py first.")
        fd = os.open(ENV, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
        with os.fdopen(fd, "w", encoding="ascii") as output:
            for key in ("POSTGRES_PASSWORD", "REDIS_PASSWORD", "JWT_SECRET", "TOTP_KEY"):
                output.write(f"LITE_{key}={secrets.token_hex(32)}\n")
        print("Created .env.lite.local. Keep it private and back it up.", flush=True)
    if action == ["init"]:
        return
    args = {
        "up": ["up", "--build", "--detach", "--wait"],
        "stop": ["stop"],
        "status": ["ps"],
    }
    command = ["docker", "compose", "--env-file", str(ENV), "-f", "compose.yaml"]
    result = subprocess.run(command + args[action[0]], cwd=ROOT)
    if result.returncode:
        raise SystemExit(result.returncode)
    if action == ["up"]:
        address = subprocess.check_output(command + ["port", "app", "8080"], cwd=ROOT, text=True)
        print(f"Sub2API Lite  http://{address.strip()}/")


if __name__ == "__main__":
    main()
