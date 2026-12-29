#!/usr/bin/env bash
set -euo pipefail

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
echo "Extract flashcards from a sample page and export them to CSV."
python3 - "${BIN:-out/url2anki}" "$work/cards.csv" <<'PY'
import http.server
import subprocess
import sys
import threading


class Glossary(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.send_header("Content-Type", "text/html")
        self.end_headers()
        self.wfile.write(b"""<dl>
            <dt>What does HTTP stand for?</dt><dd>Hypertext Transfer Protocol</dd>
            <dt>What does HTML stand for?</dt><dd>Hypertext Markup Language</dd>
        </dl>""")


with http.server.HTTPServer(("127.0.0.1", 0), Glossary) as server:
    threading.Thread(target=server.serve_forever, daemon=True).start()
    subprocess.run([
        sys.argv[1], "--url", f"http://127.0.0.1:{server.server_port}/",
        "--question-selector", "dt", "--answer-selector", "dd",
        "--output-file", sys.argv[2], "--preview=false",
    ], check=True)
PY
cat "$work/cards.csv"
