# Builds the anycall-switch program from this checkout. Sourced by install.sh and update.sh.
# Uses a pinned, checksum-checked Go from go.dev, kept in /usr/local/lib/anycall-go for later updates.

ANYCALL_GO_VERSION="1.27.5"
ANYCALL_GO_DIR=/usr/local/lib/anycall-go

anycall_go() {
  local arch sum tgz
  case "$(uname -m)" in
    x86_64)  arch=amd64; sum=174b28eaedab04ef98bf14ee72d24122d14f66fcde618c76028b61d9f88fff91 ;;
    aarch64) arch=arm64; sum=6646f0fca41f88090aef3ebbfc2b93a80b33c329f16f8a140302809eea0ebbdb ;;
    *) echo "Unsupported processor: $(uname -m) (amd64 or arm64 only)." >&2; return 1 ;;
  esac
  if [ -e "$ANYCALL_GO_DIR/.complete" ] && [ "$("$ANYCALL_GO_DIR/bin/go" env GOVERSION)" = "go$ANYCALL_GO_VERSION" ]; then
    return 0
  fi
  tgz="$(mktemp /tmp/anycall-go.XXXXXX.tar.gz)"
  curl -fsSL --retry 3 -o "$tgz" "https://go.dev/dl/go${ANYCALL_GO_VERSION}.linux-${arch}.tar.gz"
  echo "$sum  $tgz" | sha256sum -c --quiet - || { rm -f "$tgz"; echo "Go download failed its checksum." >&2; return 1; }
  # beside the old one, and only a complete one takes its place
  rm -rf "$ANYCALL_GO_DIR.new" && mkdir -p "$ANYCALL_GO_DIR.new"
  tar -xzf "$tgz" -C "$ANYCALL_GO_DIR.new" --strip-components=1 && touch "$ANYCALL_GO_DIR.new/.complete" \
    || { rm -rf "$ANYCALL_GO_DIR.new" "$tgz"; echo "Go could not be unpacked. Is the disk full?" >&2; return 1; }
  rm -f "$tgz"
  rm -rf "$ANYCALL_GO_DIR" && mv "$ANYCALL_GO_DIR.new" "$ANYCALL_GO_DIR"
}

# build_switch <src-core-dir> <output-file>
build_switch() {
  local src="$1" out="$2" cache
  anycall_go || return 1
  cache="$(mktemp -d /var/tmp/anycall-build.XXXXXX)"
  ( cd "$src" && GOCACHE="$cache/cache" GOMODCACHE="$cache/mod" GOPATH="$cache/path" GOTOOLCHAIN=local CGO_ENABLED=0 \
      "$ANYCALL_GO_DIR/bin/go" build -trimpath -ldflags "-s -w" -o "$out" ./cmd/anycall-switch )
  local rc=$?
  rm -rf "$cache"
  return $rc
}
