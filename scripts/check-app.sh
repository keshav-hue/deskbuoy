#!/bin/zsh
# Checks the packaged app: first run, background service and recovery. Uses its own name, port and
# folder and a made-up screen, so an installed Deskbuoy is not touched. Pictures go to the given folder.
set -u
root=${0:A:h:h}
pictures=${1:-$(mktemp -d)}
work=$(mktemp -d) || exit 1
work=${work:A}   # macOS reports the real path of running programs
id=deskbuoy.check
bin=$work/Deskbuoy.app/Contents/MacOS/Deskbuoy
log=$HOME/Library/Logs/$id.log
export DESKBUOY_HOME=$work/data
failed=0
ok() { if eval "$2"; then echo "PASS $1"; else echo "FAIL $1"; failed=1; fi }
pid() { pgrep -f "^$bin\$" | head -1 }
link() { pgrep -f "${work:t}/Deskbuoy.app/Contents/MacOS/DeskbuoyLink " | head -1 }
up() { for i in {1..120}; do curl -s -m 1 http://127.0.0.1:8799/ 2>/dev/null | grep -q 'One-time code' && return 0; sleep 0.25; done; return 1 }
finish() { DESKBUOY_HOME=$work/data "$bin" stop >/dev/null 2>&1; launchctl bootout gui/$(id -u)/$id 2>/dev/null; rm -f "$HOME/Library/LaunchAgents/$id.plist" "$log"; rm -rf "$work" }
trap finish EXIT
rm -f "$log"
mkdir -p "$pictures"

DESKBUOY_ID=$id "$root/scripts/package.sh" "$work" || exit 1
start() { open 2>/dev/null --env DESKBUOY_HOME=$work/data --env DESKBUOY_FAKE=1 --env PORT=8799 --env DESKBUOY_SNAPSHOTS="$pictures" \
  --env DESKBUOY_FAKE_LINK='{"kind":"on","url":"https://my-desk.example.ts.net"}' "$work/Deskbuoy.app" }
start
for i in {1..60}; do grep -qs 'Snapshots saved' "$log" && break; sleep 0.25; done
ok "opens in the background" '[[ -n $(pid) ]]'
ok "starts at login" 'plutil -lint -s "$HOME/Library/LaunchAgents/$id.plist"'
ok "nothing is reachable before a password exists" '! curl -s -m 1 http://127.0.0.1:8799/ >/dev/null && [[ -z $(link) ]]'

expect -c 'spawn '$bin' setup; expect "Password: "; send "check app password\r"; expect "again: "; send "check app password\r"; expect eof' >/dev/null
echo '{"linkOn":true,"name":"my-desk","setupDone":true,"signedIn":true}' > "$work/data/settings.json"
start; sleep 1   # with its window open, which once kept it from coming back
kill -9 $(pid); SECONDS=0
ok "comes back after a crash and serves the login page" up
echo "     back after $SECONDS seconds"
for i in {1..20}; do [[ -n $(link) ]] && break; sleep 0.25; done
ok "link helper runs, and settings from an older version are understood" '[[ -n $(link) ]]'
ok "signed with a lasting certificate" 'codesign -d -r- "$work/Deskbuoy.app" 2>/dev/null | grep -q "certificate leaf"'
ok "has an icon" '[[ -s $work/Deskbuoy.app/Contents/Resources/Deskbuoy.icns ]]'
app1=$(pid) link1=$(link)
kill -9 $link1; sleep 3.5
ok "link helper is started again" '[[ -n $(link) && $(link) != $link1 ]]'
ok "a link failure does not disturb the server" '[[ $(pid) == $app1 ]]'
link2=$(link); kill -9 $app1; sleep 1
ok "link helper never outlives the app" '! kill -0 $link2 2>/dev/null'
up; app2=$(pid); start; sleep 2
ok "opening it again keeps one copy" '[[ $(pgrep -f "^$bin\$" | wc -l) -eq 1 ]]'
ok "window system finished loading" 'grep -c "Snapshots saved" "$log" | grep -qv "^[01]$"'
"$bin" stop; sleep 1.5
ok "stop ends everything" '[[ -z $(pid) && -z $(link) && ! -e $HOME/Library/LaunchAgents/$id.plist ]]'
grep -v 'Snapshots' "$log" 2>/dev/null | tail -12
exit $failed
