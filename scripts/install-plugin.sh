#!/usr/bin/env bash
set -euo pipefail

version="${MIRAGE_VERSION:-1.5.1}"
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
case "$(uname -s)" in
  Linux) ;;
  Darwin) echo "Native macOS is not supported yet. Use Mirage on a Linux host." >&2; exit 1 ;;
  *) echo "Use the PowerShell installer on Windows." >&2; exit 1 ;;
esac
for tool in curl sha256sum install mktemp grep awk wc mv mkdir rm chmod basename printenv sort tr; do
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
add_path_to_shell_profiles() {
  local shell_name shell_path destination
  local line='case ":$PATH:" in *":$HOME/.local/bin:"*) ;; *) export PATH="$HOME/.local/bin:$PATH" ;; esac'
  local profiles=".profile"
  shell_path="$(printenv SHELL 2>/dev/null || true)"
  shell_name="$(basename "$shell_path")"
  case "$shell_name" in
    bash)
      profiles=".bashrc"
      if [[ -f "$HOME/.bash_profile" ]]; then
        profiles="$profiles .bash_profile"
      elif [[ -f "$HOME/.bash_login" ]]; then
        profiles="$profiles .bash_login"
      else
        profiles="$profiles .profile"
      fi
      ;;
    zsh)
      profiles=".zshrc .zprofile"
      ;;
    fish)
      line='fish_add_path "$HOME/.local/bin"'
      profiles=".config/fish/config.fish"
      mkdir -p "$HOME/.config/fish"
      ;;
  esac
  for profile in $profiles; do
    destination="$HOME/$profile"
    if [[ ! -f "$destination" ]] || ! grep -Fqx "$line" "$destination"; then
      printf '\n%s\n' "$line" >> "$destination"
    fi
  done
}
add_path_to_shell_profiles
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
        echo "Codex already has Mirage plugin $version."
        return 0
      fi
      if [[ "$installed" == *'"pluginId": "mirage@mirage-marketplace"'* ]]; then
        codex plugin remove mirage@mirage-marketplace || {
          echo 'Could not replace the Codex plugin. Close running Codex sessions and rerun the installer.' >&2
          return 1
        }
      fi
      if codex plugin marketplace list --json 2>/dev/null | grep -Fq '"name": "mirage-marketplace"'; then
        codex plugin marketplace remove mirage-marketplace || return 1
      fi
      codex plugin marketplace add MrGray17/Mirage --ref "v$version" || return 1
      codex plugin add mirage@mirage-marketplace || return 1
      ;;
    claude)
      # Pin the marketplace too: updating its default branch can install a
      # different release than the binary selected by MIRAGE_VERSION.
      if claude plugin list 2>/dev/null | grep -Fq 'mirage@mirage-marketplace'; then
        claude plugin uninstall mirage@mirage-marketplace || return 1
      fi
      if claude plugin marketplace list 2>/dev/null | grep -Fq 'mirage-marketplace'; then
        claude plugin marketplace remove mirage-marketplace || return 1
      fi
      claude plugin marketplace add "MrGray17/Mirage#v$version" || return 1
      claude plugin install mirage@mirage-marketplace || return 1
      ;;
    opencode)
      target_plugin="github:MrGray17/Mirage#v${version}::path:integrations/opencode-plugin"
      # Inventory is populated asynchronously by OpenCode's service. Inspect
      # persisted configuration without starting that service before upgrading.
      configured_sources="$(opencode debug config --standalone 2>/dev/null)" || {
        echo "Could not inspect OpenCode configuration; no plugin changes made." >&2
        return 1
      }
      if [[ ! "$configured_sources" =~ ^[[:space:]]*\[ || ! "$configured_sources" =~ \][[:space:]]*$ ]]; then
        echo "OpenCode returned an unexpected configuration format; no plugin changes made." >&2
        return 1
      fi
      while IFS= read -r current_plugin; do
        [[ -n "$current_plugin" ]] || continue
        opencode plugin remove "$current_plugin" || return 1
      done < <(printf '%s\n' "$configured_sources" | grep -oE '"github:MrGray17/Mirage#[A-Za-z0-9._/-]+::path:integrations/opencode-plugin"' | tr -d '"' | sort -u || true)
      opencode plugin add "$target_plugin" || return 1
      ;;
  esac
  echo "Configured Mirage for $name. Open a new terminal and restart it to load the plugin."
}

found=0
if [[ "$harness" == all ]]; then
  failures=()
  for name in codex claude opencode; do
    if command -v "$name" >/dev/null; then
      found=$((found + 1))
      if ! install_harness "$name"; then
        failures+=("$name")
      fi
    fi
  done
  if [[ "$found" -eq 0 ]]; then
    echo "Mirage is installed. No supported coding-agent CLI was found."
    echo "For other MCP clients, run mirage integration-config if supported, or see the agent integration guide."
  fi
  if (( ${#failures[@]} > 0 )); then
    printf "Mirage is installed, but registration failed for: %s\n" "${failures[*]}" >&2
    echo "Rerun the installer with --only and the affected agent name." >&2
    exit 1
  fi
elif [[ "$harness" != none ]]; then
  install_harness "$harness"
else
  echo "Mirage binary installed. Run 'mirage help' to see its commands."
fi

# Newer builds verify agent registration as well as the real MCP preview path.
# Keep older pinned release binaries installable until the next release ships.
help_text="$("$target" help)" || { echo "Could not read installed Mirage help." >&2; exit 1; }
if [[ "$help_text" == *"  mirage check"* ]]; then
  check_help="$("$target" check --help 2>&1)" || { echo "Could not read Mirage check help." >&2; exit 1; }
  check_agent=""
  if [[ "$check_help" == *"--agent"* ]]; then
    if [[ "$harness" == all && "$found" -gt 0 ]]; then
      check_agent="auto"
    elif [[ "$harness" != all && "$harness" != none ]]; then
      check_agent="$harness"
    fi
  fi
  if [[ -n "$check_agent" ]]; then
    check_args=(--agent "$check_agent")
    if [[ "$check_help" == *"--plugin-version"* ]]; then
      check_args+=(--plugin-version "$version")
    fi
    "$target" check "${check_args[@]}" || {
      echo "Mirage installation or agent registration check failed. See the agent integration guide." >&2
      exit 1
    }
  else
    "$target" check || {
      echo "Mirage installation check failed. See the agent integration guide." >&2
      exit 1
    }
  fi
fi

echo "Next: restart your agent and ask it to use Mirage to preview an edit."
echo "Help: https://github.com/MrGray17/Mirage/blob/main/docs/agent-harnesses.md"
