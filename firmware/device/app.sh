#!/bin/sh
# Run at boot by the vendor's rcS. Everything else lives in boot.sh.
# First, as every moment counts: record sound for the clips. The agent collects it from the pipe.
grep -q '^clip_sound="off"' /config/birdcam.conf || /config/micrec /tmp/birdcam.mic 2>/tmp/micrec.log &
dev_mcu_test --wdg_off
sh /config/boot.sh >> /tmp/birdcam-boot.log 2>&1 &
sleep 12
telnetd -l /bin/sh 2>/dev/null
