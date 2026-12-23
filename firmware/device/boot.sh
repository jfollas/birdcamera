#!/bin/sh
# birdcam boot supervisor. Installed as /config/boot.sh, started by /config/app.sh.
# Owns settings import, Wi-Fi, the SD card and birdcam-agent.
#
#   boot.sh                   run the supervisor
#   boot.sh set KEY VALUE     change one setting (e.g. over the USB-C console), then reboot
#   boot.sh import FILE       apply a settings file
#
# This busybox has no sed/cut/head/tr, so parsing is plain shell. Values are never eval'd.

CONF=${BC_CONF:-/config/birdcam.conf}
SD=${BC_SD:-/mnt/sd}
SDDEV=${BC_SDDEV:-/dev/mmcblk0p1}
AGENT=$SD/birdcam/bin/birdcam-agent
KEYS="wifi_ssid wifi_pass wifi_ssid_2 wifi_pass_2 wifi_ssid_prev wifi_pass_prev device_id token cloud_url pir pir_sensitivity pir_cooldown_s clip_s clip_sound link sleep checkin_s awake_s wake_url wake_token"
CR=$(printf '\r')
TAB=$(printf '\t')
BOM=$(printf '\357\273\277')
umask 077

say() { echo "[boot] $*"; }

trim() { # result in $T
    T=$1
    while :; do
        case $T in
            " "*|"$TAB"*) T=${T#?} ;;
            *" "|*"$TAB"|*"$CR") T=${T%?} ;;
            *) break ;;
        esac
    done
}

# parse FILE PREFIX: known keys become variables PREFIX_key, PREFIX_has_key=1
parse() {
    while IFS= read -r line || [ -n "$line" ]; do
        line=${line#"$BOM"}
        trim "$line"
        case $T in ""|"#"*) continue ;; *=*) ;; *) continue ;; esac
        k=${T%%=*}; v=${T#*=}
        trim "$k"; k=$T
        trim "$v"; v=$T
        case $v in \"*\") [ ${#v} -ge 2 ] && { v=${v#\"}; v=${v%\"}; } ;; esac
        for known in $KEYS reset; do
            # k is only expanded into a variable name after matching this fixed list
            [ "$k" = "$known" ] && eval "$2_$known=\$v; $2_has_$known=1"
        done
    done < "$1"
}

load() {
    for k in $KEYS; do eval "c_$k="; done
    [ -f "$CONF" ] && parse "$CONF" c
}

save() {
    {
        echo "# birdcam settings. Contains secrets. Change with birdcam.txt on the SD card."
        for k in $KEYS; do
            eval "v=\$c_$k"
            [ -n "$v" ] && printf '%s="%s"\n' "$k" "$v"
        done
        :
    } > "$CONF.new" && mv "$CONF.new" "$CONF" && sync
}

# apply FILE: merge into the config. Only names of changed settings go to $CHANGED.
apply() {
    for k in $KEYS reset; do eval "n_$k=; n_has_$k="; done
    CHANGED= NOTE=
    load
    parse "$1" n
    case $n_reset in yes|YES|Yes) for k in $KEYS; do eval "c_$k="; done; CHANGED=" reset" ;; esac
    # Never send the existing token to a different server.
    if [ -n "$n_cloud_url" ] && [ "$n_cloud_url" != "$c_cloud_url" ] && [ -z "$n_token" ]; then
        NOTE="cloud_url was NOT changed: a new cloud_url needs its token in the same file."
        n_cloud_url=
    fi
    if [ -n "$n_wifi_ssid" ]; then
        if [ "$n_wifi_ssid" != "$c_wifi_ssid" ]; then
            [ -n "$c_wifi_ssid" ] && c_wifi_ssid_prev=$c_wifi_ssid c_wifi_pass_prev=$c_wifi_pass
            c_wifi_pass= # an open network may leave wifi_pass out
        fi
    fi
    for k in $KEYS; do
        case $k in *_prev) continue ;; esac
        eval "v=\$n_$k; old=\$c_$k"
        [ -n "$v" ] && [ "$v" != "$old" ] && { eval "c_$k=\$v"; CHANGED="$CHANGED $k"; }
    done
    save
}

sd_import() {
    for f in "$SD/birdcam.txt" "$SD/birdcam.txt.txt"; do
        [ -f "$f" ] || continue
        if apply "$f"; then
            rm -f "$f"
            RESULT="Settings file applied. Changed:${CHANGED:- nothing}. $NOTE"
        else
            RESULT="Settings file could NOT be saved; it was left in place."
        fi
        say "$RESULT"
        sync
        return 0
    done
    return 1
}

wifi_state() { WS=$(dev_mcu_test --wifi_status 2>/dev/null); case $WS in *state:1*) return 0 ;; esac; return 1; }

report() { # readable on a computer; no secrets
    [ -d "$SD/birdcam" ] || return
    {
        echo "birdcam status, written $(date)"
        echo "Wi-Fi: ${WS:-unknown}"
        ifconfig wlan0 2>/dev/null | grep "inet addr"
        [ -n "$RESULT" ] && echo "$RESULT"
        :
    } > "$SD/birdcam-status.txt" 2>/dev/null
}

wifi_try() { # SSID PASS
    [ -n "$1" ] || return 1
    say "wifi: trying $1"
    dev_mcu_test --wifi_connect "$1" "$2" >/dev/null 2>&1
    n=0
    while [ $n -lt 15 ]; do
        sleep 3
        wifi_state && case $WS in "ssid:$1 "*) say "wifi: connected to $1"; return 0 ;; esac
        n=$((n + 1))
    done
    say "wifi: $1 failed"
    return 1
}

# After a sleep the Wi-Fi chip is usually still connected, and reconnecting costs seconds.
wifi_kept() {
    wifi_state || return 1
    case $WS in "ssid:$c_wifi_ssid "*|"ssid:$c_wifi_ssid_2 "*) ;; *) return 1 ;; esac
    ifconfig wlan0 2>/dev/null | grep -q "inet addr" || return 1
    say "wifi: still connected"
}

wifi_up() {
    wifi_try "$c_wifi_ssid" "$c_wifi_pass" ||
    wifi_try "$c_wifi_ssid_2" "$c_wifi_pass_2" ||
    wifi_try "$c_wifi_ssid_prev" "$c_wifi_pass_prev"
}

# Power down until motion, the timer, the button or USB. Runs after the agent has exited, as its
# program is on the card. Comes back only if the camera did not go to sleep.
sleep_now() {
    SECS=
    read SECS < /tmp/birdcam.sleep
    rm -f /tmp/birdcam.sleep
    case $SECS in ""|*[!0-9]*) say "sleep: no wake time"; return ;; esac
    sync
    umount "$SD" 2>/dev/null || mount -o remount,ro "$SD"
    # The agent has set the timer. The vendor's tool cannot: it keeps only the low byte, so 255 s is
    # its limit. Use it as a fallback.
    case $(dev_mcu_test --alarm_info 2>/dev/null) in
        *"bEnable:1 sec:$SECS") ;;
        *)
            [ "$SECS" -gt 240 ] && SECS=240
            say "sleep: the agent did not set the timer; using $SECS s"
            dev_mcu_test --alarm_set 1 "$SECS" >/dev/null 2>&1
            usleep 200000 ;;
    esac
    # Never sleep without a timer that is sure to wake the camera again.
    case $(dev_mcu_test --alarm_info 2>/dev/null) in
        *"bEnable:1 sec:$SECS")
            say "sleep: now, timer $SECS"
            dev_mcu_test --system_state 0 >/dev/null 2>&1
            sleep 20
            say "sleep: still awake" ;;
        *) say "sleep: the timer was not set; staying awake" ;;
    esac
    if mountpoint -q "$SD"; then
        mount -o remount,rw "$SD"
    else
        mount -t vfat -o noatime "$SDDEV" "$SD"
    fi
}

agent_stop() {
    [ -n "$AGENT_PID" ] && kill "$AGENT_PID" 2>/dev/null
    AGENT_PID=
    killall birdcam-agent 2>/dev/null
}

agent_start() {
    [ -z "$AGENT_PID" ] && [ -f "$AGENT" ] || return
    say "agent: starting"
    (
        while :; do
            BIRDCAM_CONF=$CONF "$AGENT" > /tmp/birdcam-agent.log 2>&1
            code=$?
            [ $code = 42 ] && sleep_now
            echo "[boot] agent: exited $code, restarting in 10s"
            sleep 10
        done
    ) &
    AGENT_PID=$!
}

supervise() {
    load
    MOUNTED= AGENT_PID= RESULT= DOWN=0 FIRST=1
    # The card appears a little after boot. Wait for it so its settings are used first.
    n=0
    while [ ! -b "$SDDEV" ] && [ $n -lt 80 ]; do usleep 100000; n=$((n + 1)); done
    while :; do
        # SD card: a card put in while running is picked up too.
        if [ -n "$MOUNTED" ] && [ ! -b "$SDDEV" ]; then
            say "sd: removed"
            agent_stop
            umount -l "$SD" 2>/dev/null || umount "$SD" 2>/dev/null
            MOUNTED=
        elif [ -z "$MOUNTED" ] && [ -b "$SDDEV" ]; then
            mkdir -p "$SD"
            if mountpoint -q "$SD" || mount -t vfat -o noatime "$SDDEV" "$SD"; then
                MOUNTED=1
                say "sd: mounted"
                mkdir -p "$SD/birdcam"
                if sd_import; then
                    agent_stop
                    FIRST=1
                elif [ $FIRST = 0 ]; then
                    wifi_state
                    report
                fi
            fi
        fi

        # Before Wi-Fi, which can take minutes: photos are kept on the card until it is up.
        [ -n "$MOUNTED" ] && agent_start

        if [ $FIRST = 1 ]; then
            FIRST=0
            wifi_kept || wifi_up
            report
        elif wifi_state; then
            DOWN=0
        else
            # Give the radio's own reconnect about a minute before stepping in.
            DOWN=$((DOWN + 1))
            [ $DOWN -ge 6 ] && { DOWN=0; wifi_up; report; }
        fi

        sleep 10
    done
}

case $1 in
    "") supervise ;;
    set)
        printf '%s="%s"\n' "$2" "$3" > /tmp/birdcam.set
        apply /tmp/birdcam.set; rm -f /tmp/birdcam.set
        echo "changed:${CHANGED:- nothing} $NOTE" ;;
    import) apply "$2" && echo "changed:${CHANGED:- nothing} $NOTE" ;;
    *) echo "usage: boot.sh [set KEY VALUE | import FILE]"; exit 1 ;;
esac
