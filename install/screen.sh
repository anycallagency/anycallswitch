# The live screen of install.sh: the steps, a progress bar and the time that is left. Sourced by install.sh.
# It is drawn only in a terminal; everywhere else (and with ANYCALL_PLAIN=1) the installer prints plain lines.
# Everything the installer prints goes to the log while the screen is on.

SCREEN_ON=""
SCREEN_DIR=""
SCREEN_PID=""
SCREEN_TTY=""
# seconds each step takes on a server with 2 processors; the time left is corrected while it runs
SCREEN_NAMES=("System packages" "Database" "Any Call Switch" "Phone engine (Asterisk)" "Settings, firewall and services" "HTTPS certificate")
SCREEN_SECS=(45 12 50 420 8 20)
# how far the Asterisk step is, in thousandths, after so many lines of "make" (measured; the lines come unevenly)
SCREEN_BUILD=(0 198  48 257  73 398  127 436  198 483  388 531  583 626  708 721  807 817  911 912  1058 964)

screen_start() {  # screen_start <log file> <address>
  [ -t 1 ] && [ -z "${ANYCALL_PLAIN:-}" ] && [ "${TERM:-dumb}" != dumb ] || return 0
  local size; size="$(stty size 2>/dev/null </dev/tty)" || return 0
  [ "${size% *}" -ge 18 ] && [ "${size#* }" -ge 50 ] || return 0
  # started in the background: it may not change the terminal, so plain lines
  local pg tpg; read -r pg tpg < <(ps -o pgid=,tpgid= -p $$) || return 0
  [ "$pg" = "$tpg" ] || return 0
  SCREEN_DIR="$(mktemp -d /tmp/anycall-screen.XXXXXX)"
  SCREEN_TTY="$(stty -g </dev/tty)"
  exec 3>&1 4>&2
  SCREEN_ON=1
  trap '' TSTP TTOU   # Ctrl-Z would leave the shell on this screen
  stty -echo </dev/tty || true
  printf '\033[?1049h\033[?25l\033[2J' >&3
  screen_draw "$1" "$2" "$$" </dev/null >&3 2>/dev/null &
  SCREEN_PID=$!
}

# the next step begins: 0 is the first one
screen_step() { [ -z "$SCREEN_ON" ] || printf '%s %s\n' "$1" "$(date +%s)" >> "$SCREEN_DIR/steps"; }

# where the long build prints its lines, for the bar
screen_build_log() { if [ -n "$SCREEN_ON" ]; then echo "$SCREEN_DIR/build"; else echo /dev/null; fi; }

# back to the normal terminal
screen_stop() {
  [ -n "$SCREEN_ON" ] || return 0
  SCREEN_ON=""
  kill "$SCREEN_PID" 2>/dev/null || true
  wait "$SCREEN_PID" 2>/dev/null || true
  rm -rf "$SCREEN_DIR"   # first: after a lost connection the lines below can fail
  printf '\033[0m\033[?25h\033[?1049l' >&3 2>/dev/null || true
  ( trap '' TTOU; stty "$SCREEN_TTY" </dev/tty ) 2>/dev/null || true
  exec 1>&3 2>&4 3>&- 4>&-
}

screen_clock() { printf -v "$1" '%d:%02d' $(( $2 / 60 )) $(( $2 % 60 )); }

screen_draw() {  # screen_draw <log file> <address> <pid of the installer>
  set +eu
  export LC_ALL=C.UTF-8
  local log="$1" addr="$2" boss="$3" cores i n t now step=0 begun frac done_s total left shown=-1 last=0 tick=0
  local skip; skip="$(( $(stat -c %s "$log" 2>/dev/null || echo 0) + 1 ))"   # an earlier run may be in the log already
  local rows cols width high line text text2 pct bar full wave spin el lines=0 pkgs=0 have need speed
  local -a secs=("${SCREEN_SECS[@]}") from=() took=() W S
  local O=$'\033[38;5;208m' G=$'\033[38;5;245m' B=$'\033[1m' K=$'\033[38;5;42m' X=$'\033[0m' E=$'\033[K'
  local ok="✓" todo="·" fill="█" rest="░"
  W=(▁ ▂ ▃ ▄ ▅ ▆ ▇ █); S=(⠋ ⠙ ⠹ ⠸ ⠼ ⠴ ⠦ ⠧ ⠇ ⠏)
  if [ "$TERM" = linux ]; then ok="+"; todo="."; fill="#"; rest="."; W=(. . : : + + "#" "#"); S=("|" / - "\\"); fi
  trap 'exit 0' TERM
  renice -n 5 -p "$BASHPID" >/dev/null 2>&1   # the build comes first, but the clock must not freeze
  printf -v begun '%(%s)T' -1; from[0]=$begun
  # the two builds go faster with more processors, but not all of their work is shared
  cores="$(nproc)"; [ "$cores" -gt 8 ] && cores=8
  secs[2]=$(( 15 + 70 / cores )); secs[3]=$(( 90 + 660 / cores ))

  while kill -0 "$boss" 2>/dev/null; do
    printf -v now '%(%s)T' -1
    if [ "$now" != "$last" ]; then
      last=$now
      read -r rows cols < <(stty size </dev/tty)
      # a hidden or folded window can report almost nothing
      [ "${cols:-0}" -ge 20 ] || cols=20
      [ "${rows:-0}" -ge 1 ] || rows=1
      [ "${width:-0}x${high:-0}" = "${cols}x$rows" ] || printf '\033[2J'
      width=$cols; high=$rows
      if [ -s "$SCREEN_DIR/steps" ]; then
        while read -r n t; do
          [ -n "$t" ] && [ -z "${from[$n]}" ] && from[$n]=$t
          [ "$n" -gt 0 ] && [ -z "${took[$((n-1))]}" ] && took[$((n-1))]=$(( t - ${from[$((n-1))]} ))
          step=$n
        done < "$SCREEN_DIR/steps"
      fi
      el=$(( now - from[step] ))
      # how far is this step, in thousandths: by what it has done where that can be seen, else by the clock
      need=${secs[$step]}; frac=$(( el * 1000 / need ))
      text="$(tail -c 400 "$log" 2>/dev/null | tr -d '\r' | sed 's/\x1b\[[0-9;]*[A-Za-z]//g' | grep -v '^[[:space:]]*$' | tail -n 1)"
      if [ "$step" = 0 ]; then
        have="$(tail -c "+$skip" "$log" | grep -cE '^(Unpacking|Setting up) ')"; n="$(tail -c "+$skip" "$log" | grep -oE '[0-9]+ newly installed|Installing: [0-9]+' | grep -oE '[0-9]+' | tail -n 1)"
        [ -n "$n" ] && [ "$n" -gt 0 ] && frac=$(( 200 + have * 800 / (2 * n) ))
      elif [ "$step" = 3 ] && [ -s "$SCREEN_DIR/build" ]; then
        lines="$(wc -l < "$SCREEN_DIR/build")"; frac=964
        for (( i = 2; i < ${#SCREEN_BUILD[@]}; i += 2 )); do
          if [ "$lines" -lt "${SCREEN_BUILD[i]}" ]; then
            n=${SCREEN_BUILD[i-2]}; have=${SCREEN_BUILD[i-1]}
            frac=$(( have + (lines - n) * (SCREEN_BUILD[i+1] - have) / (SCREEN_BUILD[i] - n) )); break
          fi
        done
        text="$(tail -n 1 "$SCREEN_DIR/build" | sed 's/^[[:space:]]*//')"
      fi
      [ "$step" = 3 ] && [ ! -s "$SCREEN_DIR/build" ] && [ "$frac" -gt 198 ] && frac=198
      [ "$frac" -gt 970 ] && frac=970
      # seconds left: this step by its own speed once that is known, the others as planned
      left=$(( need - need * frac / 1000 ))
      if [ "$frac" -ge 250 ] && [ "$frac" -lt 970 ] && [ "$el" -ge 15 ]; then left=$(( (left + el * (1000 - frac) / frac * 3) / 4 )); fi
      total=0; done_s=0
      for i in "${!secs[@]}"; do
        total=$(( total + secs[i] ))
        [ "$i" -lt "$step" ] && done_s=$(( done_s + secs[i] ))
        [ "$i" -gt "$step" ] && left=$(( left + secs[i] ))
      done
      pct=$(( (done_s * 1000 + need * frac) / total / 10 )); [ "$pct" -gt 99 ] && pct=99
      [ "$pct" -lt "${full:-0}" ] && pct=$full; full=$pct       # the bar never goes back
      # the clock counts down second by second and is moved gently when the estimate changes
      if [ "$shown" -lt 0 ]; then shown=$left; else
        shown=$(( shown - 1 )); n=$(( left - shown ))
        if [ "$n" -gt 20 ]; then shown=$(( shown + n / 10 + 1 )); elif [ "$n" -lt -20 ]; then shown=$(( shown + n / 10 )); fi
      fi
      [ "$shown" -lt 0 ] && shown=0
    fi

    wave=""; for i in 0 1 2 3 4 5 6 7 8 9 10 11; do n=$(( (tick * (3 + i % 4) + i * i * 5) % 14 )); [ "$n" -gt 7 ] && n=$(( 14 - n )); wave+="${W[$(( n > 7 ? 7 : n ))]}"; done
    spin="${S[$(( tick % ${#S[@]} ))]}"
    line=$'\033[H'"$E"$'\n'"   $O$wave$X   ${B}ANY CALL SWITCH$X$E"$'\n'"                  ${G}installing on $addr$X$E"$'\n'"$E"$'\n'
    for i in "${!SCREEN_NAMES[@]}"; do
      if [ "$i" -lt "$step" ]; then screen_clock t "${took[$i]:-0}"; printf -v text2 '   %s%s%s  %-34s %s%6s%s' "$K" "$ok" "$X" "${SCREEN_NAMES[$i]}" "$G" "$t" "$X"
      elif [ "$i" = "$step" ]; then screen_clock t "$(( now - from[step] ))"; printf -v text2 '   %s%s%s  %s%-34s%s %6s' "$O" "$spin" "$X" "$B" "${SCREEN_NAMES[$i]}" "$X" "$t"
      else printf -v text2 '   %s%s  %s%s' "$G" "$todo" "${SCREEN_NAMES[$i]}" "$X"; fi
      line+="$text2$E"$'\n'
    done
    n=$(( width - 14 )); [ "$n" -gt 46 ] && n=46; have=$(( n * pct / 100 )); bar=""
    for (( i = 0; i < n; i++ )); do [ "$i" -eq "$have" ] && bar+="$G"; if [ "$i" -lt "$have" ]; then bar+="$fill"; else bar+="$rest"; fi; done
    line+="$E"$'\n'"   $O$bar$X  $B$pct%$X$E"$'\n'"$E"$'\n'
    screen_clock t "$shown"; screen_clock i "$(( now - begun ))"
    if [ "$shown" -gt 0 ]; then text2="Time left: about $B$O$t$X"; else text2="${B}Almost done$X"; fi
    line+="   $text2     ${G}running for $i$X$E"$'\n'"$E"$'\n'"   $G${text:0:$(( width - 5 ))}$X$E"$'\n'"   ${G}Full log: $log$X$E"$'\033[J'
    if [ "$high" -lt 18 ]; then   # no room for the steps: one line
      line=" $spin ${SCREEN_NAMES[$step]}  $pct%"; [ "$shown" -gt 0 ] && line+="  about $t left"
      line=$'\033[H'"${line:0:$(( width - 1 ))}"$'\033[J'
    fi
    printf '%s' "${line//$'\n'/$'\r\n'}"   # sudo may switch the terminal to raw mode for a moment
    tick=$(( tick + 1 ))
    sleep 0.25
  done
  # the installer is gone without saying goodbye: give the terminal back
  printf '\033[0m\033[?25h\033[?1049l'; stty sane </dev/tty; rm -rf "$SCREEN_DIR"
}
