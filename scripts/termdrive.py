"""Tiny pty driver: run a TUI in a real pseudo-terminal, feed it keys, read the
screen back through a terminal emulator (pyte) and render it to PNG.

Used by scripts/ptycheck.py. Needs: pip install pyte pillow
"""
import fcntl
import os
import pty
import select
import signal
import struct
import termios
import time

import pyte
from PIL import Image, ImageDraw, ImageFont

FONT = "/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf"
FONT_BOLD = "/usr/share/fonts/truetype/dejavu/DejaVuSansMono-Bold.ttf"

NAMED = {
    "black": "000000", "red": "cd3131", "green": "0dbc79", "brown": "e5e510",
    "blue": "2472c8", "magenta": "bc3fbc", "cyan": "11a8cd", "white": "e5e5e5",
    "brightblack": "666666", "brightred": "f14c4c", "brightgreen": "23d18b",
    "brightbrown": "f5f543", "brightblue": "3b8eea", "brightmagenta": "d670d6",
    "brightcyan": "29b8db", "brightwhite": "ffffff",
}

KEYS = {
    "enter": "\r", "esc": "\x1b", "tab": "\t", "backspace": "\x7f",
    "up": "\x1b[A", "down": "\x1b[B", "right": "\x1b[C", "left": "\x1b[D",
    "pgdown": "\x1b[6~", "pgup": "\x1b[5~", "home": "\x1b[H", "end": "\x1b[F",
    "ctrl+c": "\x03", "ctrl+s": "\x13", "ctrl+b": "\x02", "ctrl+d": "\x04",
    "ctrl+u": "\x15", "ctrl+r": "\x12", "ctrl+e": "\x05", "ctrl+z": "\x1a",
}


class Term:
    def __init__(self, argv, rows=34, cols=120, env=None, cwd=None):
        self.rows, self.cols = rows, cols
        self.screen = pyte.Screen(cols, rows)
        self.stream = pyte.ByteStream(self.screen)
        e = {k: v for k, v in os.environ.items() if k not in ("NO_COLOR", "FORCE_COLOR", "CLICOLOR")}
        e.update({"TERM": "xterm-256color", "COLORTERM": "truecolor"})
        e.update(env or {})
        pid, fd = pty.fork()
        if pid == 0:
            if cwd:
                os.chdir(cwd)
            os.execvpe(argv[0], argv, e)
        self.pid, self.fd = pid, fd
        fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", rows, cols, 0, 0))
        os.kill(pid, signal.SIGWINCH)
        self.raw = b""

    def pump(self, quiet=0.25, timeout=5.0):
        """Read until output has been quiet for `quiet` seconds."""
        end = time.time() + timeout
        last = time.time()
        while time.time() < end:
            r, _, _ = select.select([self.fd], [], [], 0.05)
            if r:
                try:
                    data = os.read(self.fd, 65536)
                except OSError:
                    return False
                if not data:
                    return False
                self.raw += data
                # Answer the terminal queries a real emulator would answer
                # (background colour and cursor position), else termenv stalls.
                if b"\x1b]11;?" in data:
                    os.write(self.fd, b"\x1b]11;rgb:0d0d/0e0e/1414\x1b\\")
                if b"\x1b[6n" in data:
                    os.write(self.fd, b"\x1b[1;1R")
                self.stream.feed(data)
                last = time.time()
            elif time.time() - last >= quiet:
                break
        return True

    def send(self, *keys, quiet=0.25):
        for k in keys:
            self.write(KEYS.get(k, k))
            self.pump(quiet)

    def write(self, s):
        os.write(self.fd, s.encode() if isinstance(s, str) else s)

    def text(self):
        return "\n".join(l.rstrip() for l in self.screen.display)

    def has(self, s):
        return s in self.text()

    def wait_for(self, s, timeout=5.0):
        end = time.time() + timeout
        while time.time() < end:
            self.pump(0.1, 0.5)
            if self.has(s):
                return True
        return False

    def resize(self, rows, cols):
        self.rows, self.cols = rows, cols
        self.screen.resize(rows, cols)
        fcntl.ioctl(self.fd, termios.TIOCSWINSZ, struct.pack("HHHH", rows, cols, 0, 0))
        os.kill(self.pid, signal.SIGWINCH)
        self.pump(0.4)

    def alive(self):
        try:
            p, _ = os.waitpid(self.pid, os.WNOHANG)
            return p == 0
        except ChildProcessError:
            return False

    def wait_exit(self, timeout=3.0):
        end = time.time() + timeout
        while time.time() < end:
            self.pump(0.1, 0.3)
            try:
                p, st = os.waitpid(self.pid, os.WNOHANG)
            except ChildProcessError:
                return 0
            if p:
                return os.waitstatus_to_exitcode(st)
        return None

    def kill(self):
        try:
            os.kill(self.pid, signal.SIGKILL)
            os.waitpid(self.pid, 0)
        except (ProcessLookupError, ChildProcessError):
            pass

    def png(self, path, scale=1.0, size=15):
        font = ImageFont.truetype(FONT, int(size * scale))
        bold = ImageFont.truetype(FONT_BOLD, int(size * scale))
        cw = round(font.getlength("M"))
        ch = int(size * scale * 1.3)
        pad = 14
        bg_default = (13, 14, 20)
        fg_default = (214, 217, 226)
        img = Image.new("RGB", (self.cols * cw + 2 * pad, self.rows * ch + 2 * pad), bg_default)
        d = ImageDraw.Draw(img)

        def rgb(c, default):
            if c == "default":
                return default
            if c in NAMED:
                c = NAMED[c]
            try:
                return tuple(int(c[i:i + 2], 16) for i in (0, 2, 4))
            except Exception:
                return default

        for y in range(self.rows):
            line = self.screen.buffer[y]
            for x in range(self.cols):
                c = line[x]
                fg, bg = rgb(c.fg, fg_default), rgb(c.bg, bg_default)
                if c.reverse:
                    fg, bg = bg, fg
                px, py = pad + x * cw, pad + y * ch
                if bg != bg_default:
                    d.rectangle([px, py, px + cw, py + ch], fill=bg)
                if c.data.strip():
                    d.text((px, py), c.data, font=bold if c.bold else font, fill=fg)
                if c.underscore:
                    d.line([px, py + ch - 3, px + cw, py + ch - 3], fill=fg)
        # cursor
        img.save(path)
