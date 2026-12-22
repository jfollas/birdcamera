#!/usr/bin/env python3
"""Timestamped serial logger for the camera board's MCU debug UART.

Usage (Windows):
    pip install pyserial
    python serial_logger.py COM5
    python serial_logger.py COM5 --baud 115200 --out logs

Every received line is printed and written to a log file with a host
timestamp. Raw bytes also go to a .bin file so nothing is lost to
decoding. Anything you type (plus Enter) is sent to the board, so you
can try AT / AT+HELP / help. Ctrl+C quits.

If the port disappears (board reset, cable bump), it reconnects.
"""

import argparse
import datetime as dt
import os
import sys
import threading
import time

try:
    import serial
except ImportError:
    sys.exit("pyserial is missing: pip install pyserial")


def ts():
    return dt.datetime.now().strftime("%Y-%m-%d %H:%M:%S.%f")[:-3]


class Logger:
    def __init__(self, args):
        self.args = args
        self.ser = None
        self.stop = threading.Event()
        os.makedirs(args.out, exist_ok=True)
        stamp = dt.datetime.now().strftime("%Y%m%d_%H%M%S")
        base = os.path.join(args.out, f"{args.port.replace('/', '_')}_{stamp}")
        self.txt = open(base + ".log", "a", encoding="utf-8", buffering=1)
        self.raw = open(base + ".bin", "ab", buffering=0)
        self.buf = bytearray()
        self.line_start = None
        print(f"[logger] writing {base}.log and {base}.bin")

    def note(self, msg):
        line = f"[{ts()}] ### {msg}"
        print(line, flush=True)
        self.txt.write(line + "\n")

    def open_port(self):
        while not self.stop.is_set():
            try:
                self.ser = serial.Serial(self.args.port, self.args.baud, timeout=0.1)
                self.note(f"opened {self.args.port} @ {self.args.baud}")
                return True
            except serial.SerialException as e:
                self.note(f"open failed ({e}); retrying in 2s")
                time.sleep(2)
        return False

    def emit_line(self, data):
        text = data.decode("utf-8", errors="replace").rstrip("\r")
        line = f"[{self.line_start or ts()}] {text}"
        print(line, flush=True)
        self.txt.write(line + "\n")
        self.line_start = None

    def read_loop(self):
        last_rx = time.monotonic()
        while not self.stop.is_set():
            if self.ser is None and not self.open_port():
                return
            try:
                chunk = self.ser.read(4096)
            except (serial.SerialException, OSError) as e:
                self.note(f"port error ({e}); reconnecting")
                try:
                    self.ser.close()
                except Exception:
                    pass
                self.ser = None
                continue

            now = time.monotonic()
            if chunk:
                self.raw.write(chunk)
                if self.line_start is None and not self.buf:
                    self.line_start = ts()
                self.buf.extend(chunk)
                while b"\n" in self.buf:
                    line, _, rest = self.buf.partition(b"\n")
                    self.buf = bytearray(rest)
                    self.emit_line(bytes(line))
                    if self.buf:
                        self.line_start = ts()
                last_rx = now
            elif self.buf and now - last_rx > 0.5:
                # flush a partial line (e.g. a prompt with no newline)
                self.emit_line(bytes(self.buf))
                self.buf.clear()
            elif self.args.idle and now - last_rx > self.args.idle:
                self.note(f"no data for {self.args.idle}s")
                last_rx = now

    def input_loop(self):
        eol = {"cr": b"\r", "lf": b"\n", "crlf": b"\r\n"}[self.args.eol]
        while not self.stop.is_set():
            try:
                cmd = sys.stdin.readline()
            except (EOFError, KeyboardInterrupt):
                return
            if not cmd:
                return
            cmd = cmd.rstrip("\r\n")
            if self.ser is None:
                self.note("not connected; input dropped")
                continue
            try:
                self.ser.write(cmd.encode() + eol)
                self.note(f"TX: {cmd!r}")
            except serial.SerialException as e:
                self.note(f"write failed ({e})")

    def run(self):
        reader = threading.Thread(target=self.read_loop, daemon=True)
        reader.start()
        if not self.args.no_input:
            threading.Thread(target=self.input_loop, daemon=True).start()
        try:
            while reader.is_alive():
                reader.join(0.5)
        except KeyboardInterrupt:
            pass
        finally:
            self.stop.set()
            if self.buf:
                self.emit_line(bytes(self.buf))
            self.note("stopped")
            if self.ser:
                self.ser.close()
            self.txt.close()
            self.raw.close()


def main():
    p = argparse.ArgumentParser(description=__doc__,
                                formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("port", help="serial port, e.g. COM5 or /dev/ttyUSB0")
    p.add_argument("--baud", type=int, default=115200)
    p.add_argument("--out", default="logs", help="log folder (default: logs)")
    p.add_argument("--eol", choices=["cr", "lf", "crlf"], default="crlf",
                   help="line ending sent after typed commands (default: crlf)")
    p.add_argument("--idle", type=float, default=60,
                   help="note silence after N seconds (0 = off, default 60)")
    p.add_argument("--no-input", action="store_true", help="listen only")
    Logger(p.parse_args()).run()


if __name__ == "__main__":
    main()
