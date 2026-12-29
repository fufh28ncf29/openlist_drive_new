"""Check the player's actual stdin handoff and loopback streaming, offline."""
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import os
import platform
import re
import subprocess
import tempfile
import threading

from media_bundle import OUT, WIN, run

folder = OUT if WIN else OUT / platform.machine()
ff = folder / ("ffmpeg.exe" if WIN else "ffmpeg")
mpv = folder / ("mpv.exe" if WIN else "mpv.app/Contents/MacOS/mpv")
served = threading.Event()


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path != "/stream/test/video.mkv":
            self.send_error(404)
            return
        span = self.headers.get("Range")
        start, end = 0, len(data)-1
        if span:
            match = re.fullmatch(r"bytes=(\d+)-(\d*)", span)
            if not match or int(match[1]) > end:
                self.send_error(416)
                return
            start = int(match[1])
            end = min(end, int(match[2] or end))
        self.send_response(206 if span else 200)
        self.send_header("Accept-Ranges", "bytes")
        self.send_header("Content-Type", "video/x-matroska")
        if span:
            self.send_header("Content-Range", f"bytes {start}-{end}/{len(data)}")
        self.send_header("Content-Length", str(end-start+1))
        self.end_headers()
        self.wfile.write(data[start:end+1])
        served.set()


with tempfile.TemporaryDirectory() as tmp:
    sample = Path(tmp)/"test.mkv"
    run(ff, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=160x90:d=3", "-c:v", "libx264", sample)
    data = sample.read_bytes()
    with ThreadingHTTPServer(("127.0.0.1", 0), Handler) as server:
        threading.Thread(target=server.serve_forever, daemon=True).start()
        try:
            playlist = f"#EXTM3U\nhttp://127.0.0.1:{server.server_port}/stream/test/video.mkv\n"
            log = Path(tmp)/"player.log"
            monitor = Path(__file__).resolve().parents[1]/"backend/internal/transport/httpapi/position.lua"
            state = Path(tmp)/"progress"
            args = [mpv, "--no-config", "--no-terminal", "--no-ytdl", "--no-resume-playback",
                    "--player-operation-mode=cplayer", "--idle=no", "--keep-open=no",
                    "--force-window=no", "--vo=null", "--ao=null", "--hwdec=auto-safe",
                    "--cache=yes", "--demuxer-max-bytes=96MiB", "--demuxer-max-back-bytes=24MiB",
                    "--network-timeout=20", "--title=OpenList Drive", "--start=1.234",
                    "--script="+str(monitor), "--log-file="+str(log), "--playlist=-"]
            try:
                subprocess.run(args, input=playlist.encode(), env=dict(os.environ, DRIVE_PLAYBACK_STATE=str(state)), timeout=35, check=True)
                rows = [list(map(int, line.split())) for line in state.read_text().splitlines()]
                if not any(p >= 1200 and length > 0 for p,length,end in rows) or rows[-1][2] != 2:
                    raise RuntimeError("invalid mpv progress or EOF: " + str(rows))
                if not served.is_set():
                    raise RuntimeError("mpv did not request video data")
            except Exception:
                if log.exists():
                    print(log.read_text(errors="replace")[-4000:])
                raise
        finally:
            server.shutdown()
