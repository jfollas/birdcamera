#!/bin/sh
# Run at boot by the vendor's rcS. Everything else lives in boot.sh.
dev_mcu_test --wdg_off
sh /config/boot.sh >> /tmp/birdcam-boot.log 2>&1 &
sleep 12
telnetd -l /bin/sh 2>/dev/null
