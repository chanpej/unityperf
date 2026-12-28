# Runs the counter tool on the phone and forwards its CSV as it grows.
# usage: run.sh IDS PERIOD_MS stream|chunks TOOL
# Output: "F" new CSV, "D<row>" complete row, "T"/"P" end of a pass (P: a row is
# half written), "L<text>" tool log after a failure. The passes double as a
# heartbeat: once the computer is gone the write fails and cleanup runs.
dir=${0%/*}
cd "$dir" || exit 1
ids=$1 period=$2 mode=$3 tool=$4
pid= buf=

running() { kill -0 "$pid" 2>/dev/null; }
finish() {
  [ -n "$pid" ] || return
  kill -INT "$pid" 2>/dev/null
  n=0
  while running && [ $n -lt 20 ]; do sleep 0.1; n=$((n+1)); done
  kill -KILL "$pid" 2>/dev/null
  wait "$pid" 2>/dev/null
}
cleanup() {
  trap '' HUP INT TERM PIPE
  finish
  pid=
  cd /
  rm -rf "$dir"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM PIPE

pump() {
  line=
  while IFS= read -r line <&3; do
    echo "D$buf$line" || exit 1
    buf=
  done
  buf=$buf$line
  if [ -n "$buf" ]; then echo P || exit 1; else echo T || exit 1; fi
}

while :; do
  rm -rf out
  mkdir out || exit 1
  limit=
  [ "$mode" = chunks ] && limit="-c $((5000 / period))"
  "./$tool" r c $limit -p "$period" -o ./out "$ids" >log 2>&1 </dev/null &
  pid=$!
  open= buf=
  while :; do
    alive=
    running && alive=1
    if [ -n "$alive" ] && [ -e stop ]; then finish; alive=; fi
    if [ -z "$open" ]; then
      for f in out/*.csv; do
        [ -f "$f" ] && exec 3<"$f" && open=1 && echo F
      done
    fi
    if [ -n "$open" ]; then pump; else echo T || exit 1; fi
    [ -n "$alive" ] || break
    sleep 0.2
  done
  wait "$pid"
  code=$?
  pid=
  [ -n "$open" ] && exec 3<&-
  [ -e stop ] && exit 0
  if [ "$mode" != chunks ] || [ -z "$open" ] || [ $code -ne 0 ]; then
    while IFS= read -r line; do echo "L$line"; done <log
    exit 1
  fi
done
