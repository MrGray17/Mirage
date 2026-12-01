#!/usr/bin/env bash
set -euo pipefail

version="${MIRAGE_VERSION:-1.4.1}"
harness="all"
if [[ "${1:-}" == "--only" && $# -eq 2 ]]; then
  harness="$2"
elif [[ $# -eq 1 ]]; then
  harness="$1"
elif [[ $# -ne 0 ]]; then
  echo "Usage: install-plugin.sh [--only codex|claude|opencode|none]" >&2
  exit 2
fi
case "$harness" in
  all|codex|claude|opencode|none) ;;
  *) echo "Usage: install-plugin.sh [--only codex|claude|opencode|none]" >&2; exit 2 ;;
esac
[[ "$(uname -s)" == Linux ]] || { echo "Use the PowerShell installer on Windows." >&2; exit 1; }
for tool in curl sha256sum install mktemp; do
  command -v "$tool" >/dev/null || { echo "Missing required command: $tool" >&2; exit 1; }
done

case "$(uname -m)" in
  x86_64) arch=amd64 ;;
  aarch64) arch=arm64 ;;
  *) echo "Mirage has no Linux release for this CPU architecture." >&2; exit 1 ;;
esac

asset="mirage_${version}_linux_${arch}"
base="https://github.com/MrGray17/Mirage/releases/download/v${version}"
temporary="$(mktemp -d)"
stage=""
cleanup() {
  [[ -z "$stage" ]] || rm -f -- "$stage"
  rm -rf -- "$temporary"
}
trap cleanup EXIT

curl -fsSL --output "$temporary/$asset" "$base/$asset"
curl -fsSL --output "$temporary/SHA256SUMS" "$base/SHA256SUMS"
checksum="$(awk -v name="$asset" '$2 == name { print }' "$temporary/SHA256SUMS")"
[[ -n "$checksum" && "$(printf '%s\n' "$checksum" | wc -l)" -eq 1 ]] || {
  echo "The release checksum list has no unique entry for $asset." >&2
  exit 1
}
(cd "$temporary" && printf '%s\n' "$checksum" | sha256sum -c --status -) || {
  echo "Mirage release checksum verification failed." >&2
  exit 1
}

chmod 0755 "$temporary/$asset"
metadata="$("$temporary/$asset" version --json)"
[[ "$metadata" == *"\"version\":\"$version\""* && "$metadata" =~ \"commit\":\"[0-9a-f]{40}\" ]] || {
  echo "The downloaded Mirage binary has unexpected build identity." >&2
  exit 1
}

install_dir="$HOME/.local/bin"
mkdir -p -- "$install_dir"
target="$install_dir/mirage"
[[ ! -L "$target" && ( ! -e "$target" || -f "$target" ) ]] || {
  echo "The Mirage install target is not a regular file." >&2
  exit 1
}
first_install=false
[[ -e "$target" ]] || first_install=true
stage="$(mktemp "$install_dir/.mirage-stage.XXXXXX")"
install -m 0755 "$temporary/$asset" "$stage"
mv -f -- "$stage" "$target"
stage=""

export PATH="$install_dir:$PATH"
path_line='export PATH="$HOME/.local/bin:$PATH"'
if [[ ! -f "$HOME/.bashrc" ]] || ! grep -Fqx "$path_line" "$HOME/.bashrc"; then
  printf '\n%s\n' "$path_line" >> "$HOME/.bashrc"
fi

if [[ "$first_install" == true ]]; then
  echo "Hey there! Thanks for trying Mirage. It's still under development."
  echo "Found an issue? Report it at https://github.com/MrGray17/Mirage/issues/new"
  echo "Have a good time! :)"
fi
echo "Installed $("$target" version)"

install_harness() {
  local name="$1"
  if ! command -v "$name" >/dev/null; then
    if [[ "$harness" == all ]]; then
      return 0
    fi
    echo "Install $name first, then rerun this command." >&2
    return 1
  fi
  case "$name" in
    codex)
      installed="$(codex plugin list --marketplace mirage-marketplace --json 2>/dev/null || true)"
      if [[ "$installed" == *'"pluginId": "mirage@mirage-marketplace"'* && "$installed" == *"\"version\": \"$version\""* ]]; then
        echo "Codex already has Mirage $version."
        return 0
      fi
      if [[ "$installed" == *'"pluginId": "mirage@mirage-marketplace"'* ]]; then
        codex plugin remove mirage@mirage-marketplace
      fi
      if codex plugin marketplace list --json 2>/dev/null | grep -Fq '"name": "mirage-marketplace"'; then
        codex plugin marketplace remove mirage-marketplace
      fi
      codex plugin marketplace add MrGray17/Mirage --ref "v$version"
      codex plugin add mirage@mirage-marketplace
      ;;
    claude)
      if claude plugin list 2>/dev/null | grep -Fq 'mirage@mirage-marketplace'; then
        claude plugin marketplace update mirage-marketplace
        claude plugin update mirage@mirage-marketplace
      else
        if ! claude plugin marketplace list 2>/dev/null | grep -Fq 'mirage-marketplace'; then
          claude plugin marketplace add MrGray17/Mirage
        fi
        claude plugin install mirage@mirage-marketplace
      fi
      ;;
    opencode)
      target_plugin="github:MrGray17/Mirage#v${version}::path:integrations/opencode-plugin"
      current_plugin="$(opencode plugin list 2>/dev/null | awk '$1 == "mirage" { print $3; exit }')"
      if [[ -n "$current_plugin" && "$current_plugin" != "$target_plugin" ]]; then
        opencode plugin remove "$current_plugin"
      fi
      opencode plugin add "$target_plugin"
      ;;
  esac
  echo "Configured Mirage for $name. Open a new terminal and restart it to load the plugin."
}

if [[ "$harness" == all ]]; then
  found=0
  for name in codex claude opencode; do
    if command -v "$name" >/dev/null; then
      found=$((found + 1))
      install_harness "$name"
    fi
  done
  if [[ "$found" -eq 0 ]]; then
    echo "Mirage is installed. No supported coding-agent CLI was found; install one, then rerun this command."
  fi
elif [[ "$harness" != none ]]; then
  install_harness "$harness"
else
  echo "Mirage is ready. Run 'mirage help' to see its commands."
fi
