"""Run isolated gateway, API and trace round trips with synthetic data."""
import base64
import json
import os
from pathlib import Path
import secrets
import shutil
import subprocess
import tempfile
import time
import urllib.error
import urllib.request

base = Path(__file__).resolve().parent
client = urllib.request.build_opener(urllib.request.ProxyHandler({}))


def check(directory):
    email = 'probe@example.com'
    password = secrets.token_hex(18) + 'Aa9!'
    auth = base64.b64encode(f'{email}:{password}'.encode()).decode()
    env = dict(os.environ, ZO_ROOT_USER_EMAIL=email, ZO_ROOT_USER_PASSWORD=password,
               INGEST_AUTH=auth)
    project = 'observe-test-' + secrets.token_hex(6)

    def compose(*args):
        return subprocess.check_output(
            ['docker', 'compose', '-f', 'compose.yaml', '-p', project, '--profile', 'gateway', *args],
            cwd=directory, env=env, text=True)

    for name in ['compose.yaml', 'collector.yaml']:
        shutil.copyfile(base / name, directory / name)
    # Never bind the test to the production port or reuse a real log directory.
    config = directory / 'compose.yaml'
    config.write_text(config.read_text().replace('127.0.0.1:5080:5080', '127.0.0.1::5080')
        .replace('name: four-check-observe', 'name: ' + project + '-network')
        .replace('networks: [default, observe]', 'ports: ["127.0.0.1::4318"]\n    networks: [default, observe]'))
    gateway = directory / 'gateway'
    gateway.mkdir()
    log = gateway / 'api.log'
    log.touch(mode=0o644)
    log.chmod(0o644)
    gateway.chmod(0o755)
    api = directory / 'api'
    api.mkdir(mode=0o755)
    api_log = api / 'api.log'
    api_log.touch(mode=0o644)
    api_log.chmod(0o644)
    try:
        compose('run', '--rm', '--no-deps', 'collector', 'validate',
                '--config=/etc/otelcol-contrib/config.yaml')
        compose('up', '-d', 'openobserve')
        url = 'http://' + compose('port', 'openobserve', '5080').strip()
        for _ in range(60):
            try:
                with client.open(url + '/healthz', timeout=2):
                    break
            except OSError:
                time.sleep(1)
        else:
            raise RuntimeError('OpenObserve not ready')
        token_name = 'smoke-' + secrets.token_hex(6)
        token_url = url + '/api/default/ingestion-tokens'
        headers = {'Content-Type':'application/json', 'Authorization':'Basic ' + auth}
        request = urllib.request.Request(token_url, json.dumps({'name': token_name, 'description': 'synthetic'}).encode(), headers)
        with client.open(request, timeout=5) as response:
            assert response.status in (200, 201)
        with client.open(urllib.request.Request(token_url, headers=headers), timeout=5) as response:
            tokens = json.load(response)['data']
        token = next(item['token'] for item in tokens if item['name'] == token_name)
        ingest_auth = base64.b64encode(f'{token_name}:{token}'.encode()).decode()
        env['INGEST_AUTH'] = ingest_auth
        try:
            req = urllib.request.Request(url + '/api/default/_search', b'{}',
                {'Content-Type':'application/json', 'Authorization':'Basic ' + ingest_auth})
            client.open(req, timeout=5)
        except urllib.error.HTTPError as exc:
            assert exc.code in (401, 403), exc.code
        else:
            raise RuntimeError('ingestion token can query')
        compose('up', '-d', 'collector')
        try:
            client.open(url + '/api/default/_search', data=b'{}', timeout=5)
        except urllib.error.HTTPError as exc:
            assert exc.code in (401, 403), exc.code
        else:
            raise RuntimeError('anonymous query accepted')
        time.sleep(3)
        marker = secrets.token_hex(16)
        event = dict(time=time.strftime('%Y-%m-%dT%H:%M:%S+00:00', time.gmtime()),
                     method='GET', area='api', duration_s=0.125, status=503,
                     diagnostic_id=marker, extra='discard-this-field')
        with log.open('a') as out:
            print(json.dumps(event), file=out)
        with api_log.open('a') as out:
            print(json.dumps(dict(time=time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime()),
                msg='api_request_completed', diagnostic_id=marker, route='/synthetic/:id',
                status=503, extra='discard-this-field')), file=out)
        trace_id = secrets.token_hex(16)
        collector = 'http://' + compose('port', 'collector', '4318').strip()
        nanos = str(time.time_ns())
        trace = {'resourceSpans': [{'resource': {'attributes': [{'key':'service.name','value':{'stringValue':'smoke'}}]},
            'scopeSpans': [{'spans': [{'traceId': trace_id, 'spanId': secrets.token_hex(8),
                'name':'synthetic', 'kind':1, 'startTimeUnixNano': nanos, 'endTimeUnixNano': nanos}]}]}]}
        req = urllib.request.Request(collector + '/v1/traces', json.dumps(trace).encode(),
            {'Content-Type':'application/json'})
        with client.open(req, timeout=5) as response:
            assert response.status == 200
        found = set()
        for _ in range(30):
            now = int(time.time()*1e6)
            for stream, kind, needle in [('gateway', 'logs', marker), ('api', 'logs', marker), ('default', 'traces', trace_id)]:
                query = dict(sql=f'SELECT * FROM "{stream}"', start_time=now-120000000,
                             end_time=now, size=10)
                req = urllib.request.Request(url + '/api/default/_search?type=' + kind,
                    json.dumps(dict(query=query)).encode(),
                    {'Content-Type':'application/json', 'Authorization':'Basic '+auth})
                try:
                    with client.open(req, timeout=5) as resp:
                        hits = json.load(resp)['hits']
                    if needle in str(hits):
                        assert 'discard-this-field' not in str(hits)
                        found.add(stream)
                except urllib.error.HTTPError as exc:
                    if exc.code not in (400, 404):
                        raise
            if found == {'gateway', 'api', 'default'}:
                print('Gateway, API, trace ingestion, whitelist and anonymous denial passed')
                return
            time.sleep(1)
        raise RuntimeError('missing streams: ' + str({'gateway', 'api', 'default'} - found))
    finally:
        compose('down', '-v')


if __name__ == '__main__':
    with tempfile.TemporaryDirectory(dir=base) as directory:
        check(Path(directory))
