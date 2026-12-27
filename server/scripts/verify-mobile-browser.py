"""Run the production mobile app and Gin against a new socket-only test database."""
from pathlib import Path
import subprocess
import sys

root = Path(__file__).resolve().parents[2]
app = root / 'apps/mobile'
for tool, args in [('tsc', ['-b']), ('vite', ['build'])]:
    subprocess.run([app / 'node_modules/.bin' / tool, *args], cwd=app, check=True)
subprocess.run([sys.executable, root / 'server/scripts/verify-mobile-postgres.py',
                'TestMobileBrowser'], check=True)
