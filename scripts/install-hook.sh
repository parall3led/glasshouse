#!/usr/bin/env bash
# Makes "git push" run the checks first, on this computer, and watches what the server
# holds. Run it once in every clone. It also covers all worktrees of the clone.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

if other=$(git config core.hooksPath); then
	echo "ERROR: Git is set to use the hooks in $other, so a hook here would never run." >&2
	echo "Call scripts/pre-push from there, or unset core.hooksPath, and try again." >&2
	exit 1
fi
hooks=$(git rev-parse --git-common-dir)/hooks
mark="# installed by scripts/install-hook.sh"
for name in pre-push reference-transaction; do
	if [ -e "$hooks/$name" ] && ! grep -qxF "$mark" "$hooks/$name"; then
		echo "ERROR: $hooks/$name already exists and is not from this repo. Nothing was changed." >&2
		exit 1
	fi
done
mkdir -p "$hooks"
# The hooks themselves stay small and call the scripts of the branch that is checked out,
# so they never go stale. A push from a branch without them is refused, not waved through.
cat >"$hooks/pre-push" <<HOOK
#!/usr/bin/env bash
$mark
script=\$(git rev-parse --show-toplevel)/scripts/pre-push
if [ ! -f "\$script" ]; then
	echo "NOT PUSHED: this branch has no scripts/pre-push, so nothing can be checked. Merge main into it first." >&2
	exit 1
fi
exec bash "\$script" "\$@"
HOOK
# Git calls this one several times for every commit, so it starts no other program unless
# something from a server has changed.
cat >"$hooks/reference-transaction" <<HOOK
#!/bin/sh
$mark
[ "\$1" = committed ] || exit 0
server=
while read -r _ _ ref; do
	case \$ref in refs/remotes/*) server=1 ;; esac
done
[ -n "\$server" ] || exit 0
script=\$(git rev-parse --show-toplevel 2>/dev/null)/scripts/watch
[ ! -f "\$script" ] || exec bash "\$script" </dev/null
echo "GLASSHOUSE: this branch has no scripts/watch, so nobody has looked at what the server holds now. Run scripts/watch on a branch that has it." >&2
HOOK
chmod +x "$hooks/pre-push" "$hooks/reference-transaction"
bash scripts/watch start
echo "Installed. From now on, git push runs the checks on this computer first, and every push and"
echo "fetch looks at the board on the server."
