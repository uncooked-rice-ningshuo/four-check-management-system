"""Smoke-test a local three-SPA image with an isolated Host echo upstream."""
import argparse
import re
import shutil
import subprocess
import time
from http.client import HTTPConnection
from pathlib import Path
from tempfile import TemporaryDirectory


def docker(*args):
    return subprocess.check_output(['docker', *args], text=True).strip()


def check(port, mode, disabled):
    def get(path, status=200, host='localhost'):
        client = HTTPConnection('127.0.0.1', port, timeout=5)
        try:
            client.request('GET', path, headers={'Host': f'{host}:{port}'})
            response = client.getresponse()
            body = response.read()
            if path.startswith('/m/') and status == 200 and '/assets/' not in path:
                if 'no-store' not in response.getheader('Cache-Control', ''):
                    raise RuntimeError('mobile index cache policy')
            if response.status != status:
                raise RuntimeError((path, status, response.status))
            return response.getheader('Location') if status == 308 else body
        finally:
            client.close()

    def expect(condition, description):
        if not condition:
            raise RuntimeError(description)

    admin = get('/')
    mobile = get('/m/')
    expect(get('/m?q=1', 308) == '/m/?q=1', 'mobile relative redirect')
    expect(mobile != admin and mobile == get('/m/submissions/fixture'), 'mobile deep link')
    get('/m/absent.webp', 404)
    if disabled:
        for url in ('/student', '/student/me', '/student/assets/test.js', '/api/v1/student/me'):
            get(url, 503)
        expect(admin == get('/admin/academic'), 'admin after rollback')
        get('/api/v1/admin/student-accounts')
        return
    student = get('/student/')
    expect(admin != student and admin == get('/admin/academic'), 'admin fallback')
    expect(get('/student?q=1', 308) == '/student/?q=1', 'relative redirect')
    for path in ('login', 'me', 'activate', 'change-password'):
        expect(student == get('/student/' + path), path)
    for page, prefix in [(admin, '/assets/'), (student, '/student/assets/'), (mobile, '/m/assets/')]:
        html = page.decode()
        for ext in ('js', 'css'):
            asset = re.search(r'(?:href|src)="(' + prefix + r'[^"]+\.' + ext + r')"', html)
            expect(asset and get(asset[1]) not in (admin, student, mobile, b''), prefix + ext)
        expect(('<script defer ' if mode == 'webvpn' else '<script type="module"') in html, mode)
        get(prefix + 'absent.js', 404)
    for missing in ('/student/absent.webp', '/absent.png', '/fonts/absent.woff2'):
        get(missing, 404)
    for host in ('localhost', '127.0.0.1'):
        expect(get('/api/probe', host=host) == f'{host}:{port}'.encode(), 'external Host')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('image')
    parser.add_argument('mode', choices=['production', 'webvpn'])
    parser.add_argument('--ip-trial', action='store_true')
    parser.add_argument('--local-dist', action='store_true', help='mount local builds and gateway configuration read-only')
    args = parser.parse_args()
    for disabled in (False, True):
        run_image(args, disabled)


def run_image(args, disabled):
    with TemporaryDirectory() as directory:
        upstream = Path(directory) / 'echo.conf'
        upstream.write_text('server { listen 127.0.0.1:8080; return 200 "$http_host"; }')
        mounts = []
        if args.local_dist:
            root = Path(__file__).resolve().parents[1]
            combined = Path(directory) / 'html'
            for app, suffix in [('web', ''), ('student', '/student'), ('mobile', '/m')]:
                dist = root / 'apps' / app / 'dist'
                if not (dist / 'index.html').is_file():
                    raise RuntimeError(f'Missing {app} build')
                shutil.copytree(dist, combined / suffix.lstrip('/'), dirs_exist_ok=True)
            mounts.extend(['-v', f'{combined}:/usr/share/nginx/html:ro'])
            if not args.ip_trial:
                mounts.extend(['-v', f'{root}/deploy/nginx.conf:/etc/nginx/conf.d/default.conf:ro'])
        if args.ip_trial:
            nginx = Path(__file__).resolve().parent / 'ip-trial' / 'nginx.conf'
            mounts.extend(['-v', f'{nginx}:/etc/nginx/conf.d/default.conf:ro'])
        if disabled:
            switch = Path(__file__).resolve().with_name('student-off.conf')
            mounts.extend(['-v', f'{switch}:/etc/nginx/student-switch/off.conf:ro'])
        container = docker('run', '--rm', '--pull=never', '-d', '--add-host=api:127.0.0.1',
                           '-p', '127.0.0.1::80', '-v', f'{upstream}:/etc/nginx/conf.d/echo.conf:ro',
                           *mounts, args.image)
        try:
            port = int(docker('port', container, '80/tcp').split(':')[-1])
            for attempt in range(30):
                try:
                    check(port, args.mode, disabled)
                    print(args.image, 'rollback' if disabled else 'three-SPA routing and Host', 'passed')
                    break
                except (ConnectionError, TimeoutError):
                    if attempt == 29:
                        raise
                    time.sleep(0.2)
        finally:
            docker('stop', container)


if __name__ == '__main__':
    main()
