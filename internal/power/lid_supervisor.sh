#!/bin/sh
set -u

guard=$1
work=$2
owner=$3
recovery=/Library/LaunchDaemons/org.openbook.lid-recovery.plist
lock=/private/var/run/org.openbook.lid

# Keep the outer lock while the guard runs. If its cleanup never ran,
# the journal still identifies a change that belongs to this app.
/bin/sh -c "$guard" -- "$work" "$owner"
result=$?

if [ -f "$recovery" ]; then
    for attempt in 1 2 3; do
        if /usr/bin/pmset -a disablesleep 0 &&
            current=$(/usr/bin/pmset -g) &&
            /usr/bin/printf '%s\n' "$current" |
                /usr/bin/awk '$1 == "SleepDisabled" && $2 == 1 { disabled = 1 } END { exit disabled }'; then
            /bin/rm -f "$recovery"
            exit "$result"
        fi
        /bin/sleep 1
    done

    umask 022
    /bin/mkdir -p -m 755 "$lock"
    /usr/bin/printf '%s restore-failed\n' "${work##*/}" > "$lock/status.next"
    /bin/mv -f "$lock/status.next" "$lock/status"
    exit 1
fi
exit "$result"
