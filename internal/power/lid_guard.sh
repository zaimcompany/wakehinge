#!/bin/sh
set -eu
umask 022

work=$1
owner=$2
lock=/private/var/run/org.openbook.lid
recovery=/Library/LaunchDaemons/org.openbook.lid-recovery.plist

case "$work" in
    /private/tmp/wakehinge-lid.*) ;;
    *) exit 1 ;;
esac
case "$owner" in
    ''|*[!0-9]*) exit 1 ;;
esac
[ "$owner" -gt 1 ] || exit 1
[ -d "$work" ] && [ -f "$work/permit" ] || exit 1

# The caller serializes guards with lockf. Only the administrator writes these files.
/bin/mkdir -p -m 755 "$lock"
marker=${work##*/}
held=0
original=0
created_recovery=0

status() {
    /usr/bin/printf '%s %s\n' "$marker" "$1" > "$lock/status.next"
    /bin/mv -f "$lock/status.next" "$lock/status"
}

sleep_disabled() {
    current=$(/usr/bin/pmset -g) || return 1
    /usr/bin/printf '%s\n' "$current" |
        /usr/bin/awk '$1 == "SleepDisabled" { disabled = $2 } END { print (disabled == 1 ? 1 : 0) }'
}

restore() {
    if [ "$held" -eq 1 ] && [ "$original" -eq 0 ]; then
        if ! /usr/bin/pmset -a disablesleep 0 || [ "$(sleep_disabled)" != 0 ]; then
            return 1
        fi
    fi
    held=0
    if [ "$created_recovery" -eq 1 ]; then
        /bin/rm -f "$recovery" || return 1
        created_recovery=0
    fi
}

clean_up() {
    trap - EXIT HUP INT TERM
    if ! restore; then
        /bin/sleep 1
        restore || :
    fi
    /bin/rm -f "$lock/status" "$lock/status.next"
    /bin/rmdir "$lock" || :
}
trap clean_up EXIT
trap 'exit 0' HUP INT TERM

write_recovery() {
    # launchd reads this one-time recovery at boot if the machine lost power.
    # Create it before modifying the persistent macOS setting.
    [ ! -e "$recovery" ] || return 1
    tmp=$(/usr/bin/mktemp "${recovery}.XXXXXXXX")
    if ! /bin/cat > "$tmp" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "https://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>org.openbook.lid-recovery</string>
<key>RunAtLoad</key><true/>
<key>ProgramArguments</key><array>
<string>/bin/sh</string><string>-c</string>
<string>/usr/bin/pmset -a disablesleep 0 &amp;&amp; /bin/rm -f '/Library/LaunchDaemons/org.openbook.lid-recovery.plist'</string>
</array>
</dict></plist>
PLIST
    then
        /bin/rm -f "$tmp"
        return 1
    fi
    if ! /bin/chmod 644 "$tmp" || ! /bin/mv -f "$tmp" "$recovery"; then
        /bin/rm -f "$tmp"
        return 1
    fi
    created_recovery=1
}

fresh() {
    [ -f "$1" ] || return 1
    modified=$(/usr/bin/stat -f %m "$1") || return 1
    now=$(/bin/date +%s)
    [ "$now" -ge "$modified" ] && [ "$((now - modified))" -lt 9 ]
}

fresh "$work/permit" || exit 1
if [ -f "$recovery" ]; then
    # An earlier guard stopped after recording the original enabled-sleep state.
    /usr/bin/pmset -a disablesleep 0
    [ "$(sleep_disabled)" = 0 ] || exit 1
    /bin/rm -f "$recovery"
fi
original=$(sleep_disabled)
status ready
checks=0
while kill -0 "$owner" 2>/dev/null && fresh "$work/permit"; do
    if fresh "$work/hold"; then
        if [ "$held" -eq 0 ]; then
            if [ "$original" -eq 0 ]; then
                if ! write_recovery; then
                    status failed
                    exit 1
                fi
                held=1
                if ! /usr/bin/pmset -a disablesleep 1 || [ "$(sleep_disabled)" != 1 ]; then
                    status failed
                    exit 1
                fi
            else
                held=1
            fi
            status active
        fi
    elif [ "$held" -eq 1 ]; then
        if ! restore; then
            status failed
            exit 1
        fi
        status ready
    fi
    checks=$((checks + 1))
    if [ "$checks" -ge 4 ]; then
        checks=0
        if [ "$held" -eq 1 ] && [ "$(sleep_disabled)" != 1 ]; then
            status failed
            exit 1
        fi
    fi
    /usr/bin/touch "$lock/status"
    /bin/sleep 1
done
