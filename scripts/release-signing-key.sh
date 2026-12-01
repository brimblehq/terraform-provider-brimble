#!/usr/bin/env bash
set -euo pipefail

REPO="brimblehq/terraform-provider-brimble"
NAME="${GPG_NAME:-Brimble}"
EMAIL="${1:?Usage: ./scripts/release-signing-key.sh <email for the signing key, such as engineering@brimble.io>}"

for tool in gpg gh security pbcopy; do
  command -v "$tool" >/dev/null || { echo "$tool is missing. Install it first (gpg: brew install gnupg)." >&2; exit 1; }
done
gh auth status >/dev/null 2>&1 || { echo "Log in to GitHub first: gh auth login" >&2; exit 1; }

if gpg --list-secret-keys "$EMAIL" >/dev/null 2>&1; then
  echo "A key for $EMAIL already exists; using it."
  PASSPHRASE="$(security find-generic-password -a "$EMAIL" -s terraform-provider-brimble-gpg -w)"
else
  PASSPHRASE="$(openssl rand -base64 32)"
  security add-generic-password -a "$EMAIL" -s terraform-provider-brimble-gpg -w "$PASSPHRASE" -U
  gpg --batch --pinentry-mode loopback --passphrase "$PASSPHRASE" \
    --quick-generate-key "$NAME <$EMAIL>" rsa4096 sign never
  echo "Created a signing key for $NAME <$EMAIL>. Its passphrase is in your Keychain as terraform-provider-brimble-gpg."
fi

FINGERPRINT="$(gpg --list-secret-keys --with-colons "$EMAIL" | awk -F: '/^fpr:/ { print $10; exit }')"

gpg --batch --pinentry-mode loopback --passphrase "$PASSPHRASE" --armor --export-secret-keys "$FINGERPRINT" \
  | gh secret set GPG_PRIVATE_KEY --repo "$REPO"
printf '%s' "$PASSPHRASE" | gh secret set PASSPHRASE --repo "$REPO"
echo "Set GPG_PRIVATE_KEY and PASSPHRASE on $REPO."

gpg --armor --export "$FINGERPRINT" | pbcopy
echo
echo "The public key is on your clipboard. Add it on registry.terraform.io:"
echo "  Publish -> Provider, choose the brimblehq namespace, then Signing keys -> paste it."
echo "Key fingerprint: $FINGERPRINT"
