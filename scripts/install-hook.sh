#!/usr/bin/env bash
# Makes "git push" run the checks first, on this computer. Run it once in every clone.
# It also covers all worktrees of the clone.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

if other=$(git config core.hooksPath); then
	echo "ERROR: Git is set to use the hooks in $other, so a hook here would never run." >&2
	echo "Call scripts/pre-push from there, or unset core.hooksPath, and try again." >&2
	exit 1
fi
hook=$(git rev-parse --git-common-dir)/hooks/pre-push
mark="# installed by scripts/install-hook.sh"
if [ -e "$hook" ] && ! grep -qxF "$mark" "$hook"; then
	echo "ERROR: $hook already exists and is not from this repo. Nothing was changed." >&2
	exit 1
fi
mkdir -p "$(dirname "$hook")"
# The hook itself stays small and calls the script of the branch that is checked out,
# so it never goes stale. A branch without the script is refused, not waved through.
cat >"$hook" <<HOOK
#!/usr/bin/env bash
$mark
script=\$(git rev-parse --show-toplevel)/scripts/pre-push
if [ ! -f "\$script" ]; then
	echo "NOT PUSHED: this branch has no scripts/pre-push, so nothing can be checked. Merge main into it first." >&2
	exit 1
fi
exec bash "\$script" "\$@"
HOOK
chmod +x "$hook"
echo "Installed. From now on, git push runs the checks on this computer first."
