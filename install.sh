#!/usr/bin/env bash
set -euo pipefail

REPO_MODULE="github.com/nicchia-code/debrid-sync"
SKILL_NAME="debrid-sync"

SKILLS_ONLY=false
BIN_ONLY=false
LINK_MODE=false
UNINSTALL=false
DRY_RUN=false
AGENTS_CSV=""

usage() {
  cat <<'EOF'
Usage: install.sh [options]

Installs the debrid-sync CLI (via `go install`) and its agent skill for
Antigravity, AGY CLI, OMP, and ~/.agents/skills.

Options:
  --skills-only       Install only the agent skill (skip binary installation)
  --bin-only          Install only the debrid-sync binary (skip agent skills)
  --link              Symlink skills/debrid-sync from the local repo instead of copying
  --agent <list>      Comma-separated agents to target: antigravity,agy,omp,agents (default: all)
  --uninstall         Remove installed skills (and binary unless --skills-only)
  --dry-run           Print planned actions without modifying disk
  -h, --help          Show this help message
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --skills-only)
      SKILLS_ONLY=true
      shift
      ;;
    --bin-only)
      BIN_ONLY=true
      shift
      ;;
    --link)
      LINK_MODE=true
      shift
      ;;
    --agent)
      if [[ $# -lt 2 ]]; then
        echo "error: --agent requires a value" >&2
        exit 2
      fi
      AGENTS_CSV="$2"
      shift 2
      ;;
    --agent=*)
      AGENTS_CSV="${1#*=}"
      shift
      ;;
    --uninstall)
      UNINSTALL=true
      shift
      ;;
    --dry-run)
      DRY_RUN=true
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "error: unknown option: $1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

if [[ "$SKILLS_ONLY" == true && "$BIN_ONLY" == true ]]; then
  echo "error: --skills-only and --bin-only cannot be combined" >&2
  exit 2
fi

# Resolve script directory safely even when invoked via stdin (curl ... | bash)
SCRIPT_DIR=""
if [[ -n "${BASH_SOURCE[0]:-}" && -f "${BASH_SOURCE[0]}" ]]; then
  SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
fi

LOCAL_REPO=false
if [[ -n "$SCRIPT_DIR" && -f "$SCRIPT_DIR/go.mod" && -f "$SCRIPT_DIR/skills/$SKILL_NAME/SKILL.md" ]]; then
  LOCAL_REPO=true
fi

resolve_bin_dir() {
  local gobin
  gobin="$(go env GOBIN 2>/dev/null || true)"
  if [[ -n "$gobin" ]]; then
    echo "$gobin"
    return
  fi
  local gopath
  gopath="$(go env GOPATH 2>/dev/null || true)"
  if [[ -n "$gopath" ]]; then
    echo "${gopath%%:*}/bin"
    return
  fi
  echo "$HOME/go/bin"
}

resolve_agents() {
  local input="${1:-antigravity,agy,omp,agents}"
  local IFS=','
  local -a raw_list
  read -r -a raw_list <<< "$input"
  local -a out=()
  local item lower
  for item in "${raw_list[@]}"; do
    lower="$(echo "$item" | tr '[:upper:]' '[:lower:]' | xargs)"
    [[ -z "$lower" ]] && continue
    case "$lower" in
      antigravity|agy|omp|agents)
        out+=("$lower")
        ;;
      *)
        echo "error: unknown agent '$lower' (valid: antigravity, agy, omp, agents)" >&2
        exit 2
        ;;
    esac
  done
  printf '%s\n' "${out[@]}"
}

target_dir_for_agent() {
  case "$1" in
    antigravity) echo "$HOME/.gemini/config/skills/$SKILL_NAME" ;;
    agy)         echo "$HOME/.gemini/antigravity-cli/skills/$SKILL_NAME" ;;
    omp)         echo "$HOME/.omp/agent/skills/$SKILL_NAME" ;;
    agents)      echo "$HOME/.agents/skills/$SKILL_NAME" ;;
  esac
}

install_skills_bash() {
  local src_dir="$SCRIPT_DIR/skills/$SKILL_NAME"
  if [[ "$UNINSTALL" == false && "$LOCAL_REPO" == false ]]; then
    echo "error: local skill directory not found; install binary first or run from repo checkout" >&2
    exit 1
  fi

  local agent dir
  while IFS= read -r agent; do
    [[ -z "$agent" ]] && continue
    dir="$(target_dir_for_agent "$agent")"

    if [[ "$UNINSTALL" == true ]]; then
      if [[ ! -e "$dir" && ! -L "$dir" ]]; then
        echo "[$agent] not-found: $dir"
        continue
      fi
      if [[ "$DRY_RUN" == true ]]; then
        echo "[$agent] would-remove: $dir"
      else
        rm -rf "$dir"
        echo "[$agent] removed: $dir"
      fi
      continue
    fi

    if [[ "$LINK_MODE" == true ]]; then
      if [[ "$DRY_RUN" == true ]]; then
        echo "[$agent] would-link: $dir -> $src_dir"
      else
        mkdir -p "$(dirname "$dir")"
        rm -rf "$dir"
        ln -s "$src_dir" "$dir"
        echo "[$agent] linked: $dir -> $src_dir"
      fi
    else
      if [[ "$DRY_RUN" == true ]]; then
        echo "[$agent] would-install: $dir"
      else
        mkdir -p "$(dirname "$dir")"
        [[ -L "$dir" ]] && rm -f "$dir"
        mkdir -p "$dir"
        cp "$src_dir/SKILL.md" "$dir/SKILL.md"
        echo "[$agent] installed: $dir"
      fi
    fi
  done < <(resolve_agents "$AGENTS_CSV")
}

BIN_PATH=""
if command -v go >/dev/null 2>&1; then
  BIN_DIR="$(resolve_bin_dir)"
  BIN_PATH="$BIN_DIR/$SKILL_NAME"
elif command -v "$SKILL_NAME" >/dev/null 2>&1; then
  BIN_PATH="$(command -v "$SKILL_NAME")"
fi

if [[ "$UNINSTALL" == true ]]; then
  if [[ "$BIN_ONLY" == false ]]; then
    if [[ -n "$BIN_PATH" && -x "$BIN_PATH" && "$LINK_MODE" == false ]]; then
      cmd=("$BIN_PATH" install-skills --uninstall)
      [[ -n "$AGENTS_CSV" ]] && cmd+=(--agent "$AGENTS_CSV")
      [[ "$DRY_RUN" == true ]] && cmd+=(--dry-run)
      "${cmd[@]}"
    else
      install_skills_bash
    fi
  fi

  if [[ "$SKILLS_ONLY" == false ]]; then
    if [[ -n "$BIN_PATH" && -f "$BIN_PATH" ]]; then
      if [[ "$DRY_RUN" == true ]]; then
        echo "[bin] would-remove: $BIN_PATH"
      else
        rm -f "$BIN_PATH"
        echo "[bin] removed: $BIN_PATH"
      fi
    else
      echo "[bin] not-found: ${BIN_PATH:-debrid-sync}"
    fi
  fi
  exit 0
fi

# Step 1: Install binary via `go install`
if [[ "$SKILLS_ONLY" == false ]]; then
  if ! command -v go >/dev/null 2>&1; then
    echo "error: 'go' is required to install debrid-sync (https://go.dev/dl/)" >&2
    exit 1
  fi

  if [[ "$LOCAL_REPO" == true ]]; then
    if [[ "$DRY_RUN" == true ]]; then
      echo "[bin] would-install: (cd $SCRIPT_DIR && go install -trimpath .)"
    else
      echo "[bin] installing debrid-sync from $SCRIPT_DIR..."
      (cd "$SCRIPT_DIR" && go install -trimpath .)
      echo "[bin] installed: $BIN_PATH"
    fi
  else
    if [[ "$DRY_RUN" == true ]]; then
      echo "[bin] would-install: go install -trimpath ${REPO_MODULE}@latest"
    else
      echo "[bin] installing ${REPO_MODULE}@latest..."
      go install -trimpath "${REPO_MODULE}@latest"
      echo "[bin] installed: $BIN_PATH"
    fi
  fi

  if [[ "$DRY_RUN" == false && -n "${BIN_DIR:-}" ]]; then
    case ":$PATH:" in
      *":$BIN_DIR:"*) ;;
      *)
        echo "" >&2
        echo "Note: $BIN_DIR is not in your PATH." >&2
        echo "Add it to your shell profile:" >&2
        echo "  export PATH=\"$BIN_DIR:\$PATH\"" >&2
        ;;
    esac
  fi
fi

# Step 2: Install agent skills
if [[ "$BIN_ONLY" == false ]]; then
  if [[ "$LINK_MODE" == true ]]; then
    if [[ "$LOCAL_REPO" == false ]]; then
      echo "error: --link requires running install.sh from a local git checkout" >&2
      exit 2
    fi
    install_skills_bash
  elif [[ -n "$BIN_PATH" && -x "$BIN_PATH" ]]; then
    cmd=("$BIN_PATH" install-skills)
    [[ -n "$AGENTS_CSV" ]] && cmd+=(--agent "$AGENTS_CSV")
    [[ "$DRY_RUN" == true ]] && cmd+=(--dry-run)
    "${cmd[@]}"
  else
    install_skills_bash
  fi
fi

# Step 3: Non-interactive API key check (when bash handled skills or --bin-only)
if [[ "$DRY_RUN" == false && ( "$BIN_ONLY" == true || "$LINK_MODE" == true || ! -x "${BIN_PATH:-}" ) ]]; then
  if [[ -z "${REALDEBRID_API_KEY:-}" && -z "${RD_API_KEY:-}" ]]; then
    echo "" >&2
    echo "Note: REALDEBRID_API_KEY is not set in your current environment." >&2
    echo "Export your token from https://real-debrid.com/apitoken before using debrid-sync:" >&2
    echo "  export REALDEBRID_API_KEY=\"YOUR_TOKEN\"" >&2
  fi
fi
