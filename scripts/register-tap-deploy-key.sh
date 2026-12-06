#!/bin/sh
# Registers the key that the release workflow uses to update the Homebrew tap.
# A person runs this once (and again to replace the key); an AI agent must not.
#
# It creates an SSH key pair in a temporary folder, adds the public half to
# tsubasaxZZZ/homebrew-tap as a deploy key with write access, stores the private
# half as the Actions secret HOMEBREW_TAP_DEPLOY_KEY of tsubasaxZZZ/moatly, and
# deletes both files. The private key is never printed.
#
# Needs: ssh-keygen, and the GitHub CLI (gh) signed in as an owner of both
# repositories. If gh is set up through the 1Password plugin, it uses that.
set -eu

TAP=tsubasaxZZZ/homebrew-tap
APP=tsubasaxZZZ/moatly
SECRET=HOMEBREW_TAP_DEPLOY_KEY
TITLE="moatly release (GoReleaser)"

if command -v op >/dev/null 2>&1 && op plugin list 2>/dev/null | grep -qi 'github'; then
  gh() { op plugin run -- gh "$@"; }
fi

dir="$(mktemp -d)"
trap 'rm -rf "$dir"' EXIT INT TERM
umask 077

ssh-keygen -q -t ed25519 -N '' -C "$TITLE" -f "$dir/key"

# Remove an older key with the same title, so only one can write to the tap.
for id in $(gh repo deploy-key list --repo "$TAP" --json id,title \
              --jq ".[] | select(.title == \"$TITLE\") | .id"); do
  gh repo deploy-key delete "$id" --repo "$TAP"
done

gh repo deploy-key add "$dir/key.pub" --repo "$TAP" --title "$TITLE" --allow-write
gh secret set "$SECRET" --repo "$APP" < "$dir/key"

echo
echo "Deploy keys of $TAP:"
gh repo deploy-key list --repo "$TAP"
echo
echo "Secrets of $APP (values are never shown):"
gh secret list --repo "$APP"
