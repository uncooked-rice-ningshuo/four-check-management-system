"""Run selected Go integration cases against fresh socket-only PostgreSQL databases."""
import argparse
import json
import re
import os
from pathlib import Path
import subprocess
import tempfile

cases = {
    'TestMobileBatchBounds': ('store', 'MOBILE'),
    'TestMobileCrossDepartment': ('store', 'MOBILE'),
    'TestMobileSecondaryDepartment': ('store', 'MOBILE'),
    'TestMobileAuthorizationLockOrder': ('store', 'MOBILE'),
    'TestMobileBusiness': ('store', 'MOBILE'),
    'TestMobileConfiguredOptions': ('store', 'MOBILE'),
    'TestMobileOptionOrdering': ('store', 'MOBILE'),
    'TestMobileSessionMigration': ('auth', 'MOBILE'),
    'TestMobileSessionLimit': ('auth', 'MOBILE'),
    'TestMobileResolve': ('store', 'MOBILE'),
    'TestInspectionPostgresCRUD': ('store', 'INSPECTION'),
    'TestSubmitDepartmentBatchPostgres': ('store', 'WORKFLOW'),
    'TestReadyRequiresCurrentSchema': ('store', 'READINESS'),
    'TestDeviceSessionLimitPostgres': ('auth', 'DEVICE_SESSION'),
    'TestDeviceSessionMigrationPreservesNewestThreePostgres': ('auth', 'DEVICE_SESSION_MIGRATION'),
    'TestRefreshAtomicPostgres': ('auth', 'REFRESH'),
    'TestAccountMutationAtomicPostgres': ('auth', 'ACCOUNT_MUTATION'),
}

parser = argparse.ArgumentParser()
parser.add_argument('--race', action='store_true')
parser.add_argument('tests', nargs='*')
args = parser.parse_args()
defaults = list(cases)
cases['TestMobileBrowser'] = ('cmd/api','MOBILE_BROWSER')
if set(args.tests) - cases.keys():
    parser.error('unknown test case')
os.chdir(Path(__file__).resolve().parents[1])
env = {k:v for k,v in os.environ.items() if not k.startswith("PG") and not k.endswith("DATABASE_URL")}
env["GOPROXY"] = "off"
with tempfile.TemporaryDirectory(prefix="mobile-", dir="/tmp") as root:
    data = root + '/db'
    def run(*cmd):
        subprocess.run(cmd, env=env, check=True, stdout=subprocess.DEVNULL)
    run('initdb', '-D', data, '-A', 'trust', '--locale=C', '-E', 'UTF8')
    run('pg_ctl','-D',data,'-l',root+'/log','-o',f"-k {root} -c listen_addresses='' -F",'-w','start')
    failed = []
    try:
        for i, name in enumerate(args.tests or defaults):
            pkg, prefix = cases[name]
            package = './cmd/api' if pkg == 'cmd/api' else './internal/' + pkg
            db = f'case{i}'
            run('createdb','-h',root,db)
            result = subprocess.run(['go','test',*(['-race'] if args.race else []),package,'-count=1','-timeout=240s','-json','-run','^'+name+'$'],
                env={**env,prefix+'_TEST_DATABASE_URL':f'host={root} dbname={db} sslmode=disable'},
                stdout=subprocess.PIPE,stderr=subprocess.STDOUT,text=True)
            events = [json.loads(line) for line in result.stdout.splitlines() if line.startswith('{')]
            actions = [e['Action'] for e in events if e.get('Test') == name]
            ok = (result.returncode == 0 and 'run' in actions and 'pass' in actions
                  and not any(e['Action'] in ('skip', 'fail') for e in events))
            print(name, 'PASS' if ok else 'FAILED/SKIPPED', flush=True)
            for event in events:
                if event.get('Output','').startswith('Mobile browser '):
                    print(event['Output'].strip(), flush=True)
            if not ok:
                failed.append(name)
                for e in events:
                    match = re.search(r'[\w]+\.go:\d+|SQLSTATE [A-Z0-9]+', e.get('Output', ''))
                    if match:
                        print(match.group(), flush=True)

                    if e['Action'] in ('fail','skip') and 'Test' in e:
                        print(e['Test'], e['Action'], flush=True)
    finally:
        run('pg_ctl','-D',data,'-m','fast','-w','stop')
    if failed:
        raise SystemExit(1)
