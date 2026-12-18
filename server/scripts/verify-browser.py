#!/usr/bin/env python3
"""Run browser regressions on disposable services; never read the business .env.

Requires PostgreSQL 16 via Docker (default) or disposable native binaries
(BROWSER_DB_MODE=native), plus Go, Node 24, MinIO, mc and Google Chrome.
PLAYWRIGHT_CLI_JS may select a preinstalled official CLI; otherwise npx uses the
pinned CLI version. BROWSER_SUITE=evening-self-study verifies the dedicated evening
record, department-review, permission and weekly-report path.
Only sanitized results/screenshots remain in output/playwright.
"""
import datetime
import base64
import hmac
import json
import uuid
import zipfile
import xml.etree.ElementTree as ET
from xml.sax.saxutils import escape
import hashlib
import os
from pathlib import Path
import secrets
import signal
import shutil
import socket
import subprocess
import tempfile
import time
import urllib.error
import urllib.request

ROOT = Path(__file__).resolve().parents[2]
WEB_ROOT = ROOT / 'apps' / 'web'
RUN_ID = secrets.token_hex(5)
OUTPUT = ROOT / 'output' / 'playwright' / RUN_ID
OUTPUT.mkdir(parents=True)
ENV = dict(os.environ, GOTOOLCHAIN=os.environ.get('GOTOOLCHAIN', 'go1.25.0'))
DB_MODE = os.environ.get('BROWSER_DB_MODE', 'docker')
if DB_MODE not in ('docker', 'native'):
    raise SystemExit('BROWSER_DB_MODE must be docker or native')
for tool in (('docker',) if DB_MODE == 'docker' else ('initdb', 'postgres', 'pg_isready', 'createdb', 'psql')) + ('go', 'node', 'minio', 'mc'):
    if not shutil.which(tool):
        raise SystemExit(f'Missing required tool: {tool}')
CLI = ['node', ENV['PLAYWRIGHT_CLI_JS']] if ENV.get('PLAYWRIGHT_CLI_JS') else ['npx', '--yes', '--package', '@playwright/cli@0.1.21', 'playwright-cli']
CLI += ['-s=calendar-' + RUN_ID]
OPENER = urllib.request.build_opener(urllib.request.ProxyHandler({}))
PRIVATE_VALUES = []


def sanitize(text):
    for value in PRIVATE_VALUES + [value for key, value in ENV.items() if any(part in key for part in ('PASSWORD', 'SECRET', 'DATABASE_URL', 'MC_HOST'))]:
        if value:
            text = text.replace(value, '[redacted]')
    return text


def run(args, **kwargs):
    result = subprocess.run(args, capture_output=True, env=ENV, **kwargs)
    if result.returncode:
        diagnostic = result.stderr if isinstance(result.stderr, str) else result.stderr.decode(errors='replace')
        stdout = result.stdout if isinstance(result.stdout, str) else result.stdout.decode(errors='replace')
        if '### Error' in stdout:
            diagnostic += stdout.split('### Error', 1)[1].split('###', 1)[0]
        diagnostic = sanitize(diagnostic)
        raise RuntimeError(f'{Path(args[0]).name} failed: {diagnostic[:1500]}')
    return result


def free_port():
    with socket.socket() as sock:
        sock.bind(('127.0.0.1', 0))
        return sock.getsockname()[1]


def write_student_import_workbook(path, student_no):
    codes = ['student_no', 'name', 'grade_year', 'faculty_name', 'major_name', 'class_name', 'dormitory_area_name', 'dormitory_building_name', 'room_no', 'gender', 'enrollment_status']
    headers = ['学号', '姓名', '入学年份', '所属院系名称', '专业名称', '班级名称', '宿舍区名称', '宿舍楼名称', '宿舍号', '性别', '学籍状态']
    rows = [
        ['template_code', 'MASTER_DATA_STUDENTS', 'template_version', '1'],
        codes,
        headers,
        ['只填写第5行及之后；保留模板表头。'],
        [student_no, '临时导入学生', '2026', '', '', '', '', '', '', '', ''],
    ]
    def column_name(number):
        result = ''
        while number:
            number, remainder = divmod(number - 1, 26)
            result = chr(65 + remainder) + result
        return result
    sheet_rows = []
    for row_number, values in enumerate(rows, start=1):
        cells = ''.join(
            f'<c r="{column_name(column_number)}{row_number}" t="inlineStr"><is><t>{escape(value)}</t></is></c>'
            for column_number, value in enumerate(values, start=1)
        )
        hidden = ' hidden="1"' if row_number in (1, 2) else ''
        sheet_rows.append(f'<row r="{row_number}"{hidden}>{cells}</row>')
    files = {
        '[Content_Types].xml': '''<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>''',
        '_rels/.rels': '''<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>''',
        'xl/workbook.xml': '''<?xml version="1.0" encoding="UTF-8" standalone="yes"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="学生导入" sheetId="1" r:id="rId1"/></sheets></workbook>''',
        'xl/_rels/workbook.xml.rels': '''<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>''',
        'xl/worksheets/sheet1.xml': '''<?xml version="1.0" encoding="UTF-8" standalone="yes"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>''' + ''.join(sheet_rows) + '''</sheetData></worksheet>''',
    }
    with zipfile.ZipFile(path, 'w', zipfile.ZIP_DEFLATED) as workbook:
        for name, content in files.items():
            workbook.writestr(name, content)


def write_academic_week_import_workbook(path, week_no, start_date, end_date, multiplier='', template_code='ACADEMIC_WEEKS'):
    rows = [
        ['template_code', template_code, 'template_version', '2'],
        ['week_no', 'start_date', 'end_date', 'note', 'attendance_penalty_multiplier'],
        ['周次', '开始日期', '结束日期', '备注', '旷课违纪计入倍数'],
        ['整数；必填，ASCII 十进制整数，范围 1–60；目标学期内不能重复。',
         '日期文本；必填，严格 YYYY-MM-DD；必须位于所选学期范围内。',
         '日期文本；必填，严格 YYYY-MM-DD；不得早于开始日期，且必须位于所选学期范围内。',
         '文本；选填，最多 255 个 Unicode 字符；空白按空备注处理。',
         '整数；选填，只能填写 1 或 2；留空按普通周 1 倍处理。'],
        ['1', '2026-09-01', '2026-09-07', '示例备注', '1'],
        [str(week_no), start_date, end_date, '浏览器导入回归', multiplier],
    ]
    def column_name(number):
        result = ''
        while number:
            number, remainder = divmod(number - 1, 26)
            result = chr(65 + remainder) + result
        return result
    sheet_rows = []
    for row_number, values in enumerate(rows, start=1):
        cells = ''.join(
            f'<c r="{column_name(column_number)}{row_number}" t="inlineStr"><is><t>{escape(value)}</t></is></c>'
            for column_number, value in enumerate(values, start=1)
        )
        hidden = ' hidden="1"' if row_number in (1, 2) else ''
        sheet_rows.append(f'<row r="{row_number}"{hidden}>{cells}</row>')
    files = {
        '[Content_Types].xml': '''<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>''',
        '_rels/.rels': '''<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>''',
        'xl/workbook.xml': '''<?xml version="1.0" encoding="UTF-8" standalone="yes"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="周次导入" sheetId="1" r:id="rId1"/></sheets></workbook>''',
        'xl/_rels/workbook.xml.rels': '''<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>''',
        'xl/worksheets/sheet1.xml': '''<?xml version="1.0" encoding="UTF-8" standalone="yes"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>''' + ''.join(sheet_rows) + '''</sheetData></worksheet>''',
    }
    with zipfile.ZipFile(path, 'w', zipfile.ZIP_DEFLATED) as workbook:
        for name, content in files.items():
            workbook.writestr(name, content)


def wait_url(url):
    for _ in range(100):
        try:
            with OPENER.open(url, timeout=1) as response:
                if response.status == 200:
                    return
        except (OSError, urllib.error.URLError):
            time.sleep(0.2)
    raise RuntimeError('Disposable service did not become ready: ' + url)


def cli(*args, allow_error=False):
    result = run(CLI + list(args), cwd=OUTPUT, text=True)
    # The CLI can return exit 0 with a tool error. Treat its error marker as failure.
    if not allow_error and '### Error' in result.stdout:
        raise RuntimeError(result.stdout.split('### Error', 1)[1].split('###', 1)[0].strip())
    return result.stdout


processes = []
service_logs = {}
container_created = False
session_open = False
container = 'four-check-browser-' + RUN_ID
report = {'status': 'failed', 'cases': [], 'environment': f'disposable {DB_MODE} PostgreSQL + MinIO + real API + Vite + Chrome'}
with tempfile.TemporaryDirectory(prefix='four-check-browser-') as temporary:
    temp = Path(temporary)
    try:
        ENV.update(POSTGRES_PASSWORD=secrets.token_hex(24), MINIO_ROOT_USER='browser-root', MINIO_ROOT_PASSWORD=secrets.token_hex(24))
        if DB_MODE == 'docker':
            run(['docker', 'run', '--pull=never', '-d', '--rm', '--name', container, '--tmpfs', '/var/lib/postgresql/data', '-e', 'POSTGRES_PASSWORD', '-p', '127.0.0.1::5432', 'postgres:16-alpine'])
            container_created = True
            pg_port = run(['docker', 'port', container, '5432'], text=True).stdout.strip().split(':')[-1]
        else:
            pg_port = str(free_port())
            pg_data = temp / 'postgres'
            run(['initdb', '-D', str(pg_data), '-A', 'trust', '--no-instructions'])
            with (temp / 'postgres.log').open('w') as log:
                processes.append(subprocess.Popen(['postgres', '-D', str(pg_data), '-h', '127.0.0.1', '-p', pg_port, '-k', str(temp)], env=ENV, stdout=log, stderr=log))
        for _ in range(100):
            ready = ['docker', 'exec', container, 'pg_isready', '-h', '127.0.0.1', '-U', 'postgres'] if DB_MODE == 'docker' else ['pg_isready', '-h', '127.0.0.1', '-p', pg_port, '-U', os.environ['USER']]
            if subprocess.run(ready, capture_output=True).returncode == 0:
                break
            time.sleep(0.2)
        else:
            raise RuntimeError('Disposable PostgreSQL did not become ready')
        if DB_MODE == 'docker':
            run(['docker', 'exec', container, 'createdb', '-U', 'postgres', 'browser'])
        else:
            run(['createdb', '-h', '127.0.0.1', '-p', pg_port, 'browser'])
        def sql_command(*args):
            return ['docker', 'exec', '-i', container, 'psql', '-U', 'postgres', '-d', 'browser', *args] if DB_MODE == 'docker' else ['psql', '-h', '127.0.0.1', '-p', pg_port, '-d', 'browser', *args]
        for migration in sorted((ROOT / 'server' / 'migrations').glob('*.sql')):
            run(sql_command('-v', 'ON_ERROR_STOP=1'), input=migration.read_bytes())
        today = datetime.datetime.now(datetime.timezone(datetime.timedelta(hours=8))).date()
        monday = today - datetime.timedelta(days=today.weekday())
        # Dates move with the real API clock; expected values come from this fixture.
        anchor = today.year if today.month >= 9 else today.year - 1
        fixture = {'yearStart': f'{anchor}-09-01', 'yearEnd': f'{anchor+1}-08-31', 'weekStart': str(monday), 'weekEnd': str(monday+datetime.timedelta(days=6)), 'otherStart': str(monday+datetime.timedelta(days=7)), 'otherEnd': str(monday+datetime.timedelta(days=13))}
        fixture['importDate'] = str(today)
        week_seed_sql = '' if os.environ.get('BROWSER_SUITE') == 'academic-week-import' else f"""
INSERT INTO semester_weeks(id,semester_id,week_no,start_date,end_date,note,attendance_penalty_multiplier) VALUES
('b0000000-0000-0000-0000-000000000003','b0000000-0000-0000-0000-000000000002',1,'{fixture['weekStart']}','{fixture['weekEnd']}','浏览器回归 A',1),
('b0000000-0000-0000-0000-000000000004','b0000000-0000-0000-0000-000000000002',2,'{fixture['otherStart']}','{fixture['otherEnd']}','浏览器回归 B',1);
"""
        sql = f"""
INSERT INTO academic_years(id,name,start_date,end_date) VALUES('b0000000-0000-0000-0000-000000000001','{anchor}-{anchor+1} 学年','{fixture['yearStart']}','{fixture['yearEnd']}');
INSERT INTO semesters(id,academic_year_id,code,name,start_date,end_date) VALUES('b0000000-0000-0000-0000-000000000002','b0000000-0000-0000-0000-000000000001','FIRST','浏览器回归学期','{fixture['yearStart']}','{fixture['yearEnd']}');
{week_seed_sql}
"""
        run(sql_command('-v', 'ON_ERROR_STOP=1'), input=sql.encode())
        ids = {key: str(uuid.uuid4()) for key in ('faculty', 'major', 'grade', 'class', 'building', 'room', 'roomB', 'course', 'studentA', 'studentB', 'dormArea', 'dormBuilding', 'dormA', 'dormB')}
        fixture.update(ids)
        fixture['date'] = str(monday)
        fixture['expiry'] = (datetime.datetime.now(datetime.timezone(datetime.timedelta(hours=8))) + datetime.timedelta(hours=1)).strftime('%Y-%m-%dT%H:%M')
        fixture_sql = f"""
INSERT INTO faculties(id,name) VALUES('{ids['faculty']}','E2E faculty');
INSERT INTO grades(id,name) VALUES('{ids['grade']}','2026级');

INSERT INTO academic_year_grade_stages(academic_year_id,stage,grade_id) VALUES('b0000000-0000-0000-0000-000000000001',1,'{ids['grade']}') ON CONFLICT (academic_year_id,stage) DO UPDATE SET grade_id=EXCLUDED.grade_id;
INSERT INTO majors(id,name,faculty_id) VALUES('{ids['major']}','E2E major','{ids['faculty']}');
INSERT INTO classes(id,name,grade_id,faculty_id,major_id,enrolled_size) VALUES('{ids['class']}','E2E class','{ids['grade']}','{ids['faculty']}','{ids['major']}',2);
INSERT INTO teaching_buildings(id,name) VALUES('{ids['building']}','E2E building');
INSERT INTO classrooms(id,teaching_building_id,room_no) VALUES('{ids['room']}','{ids['building']}','101');
INSERT INTO classrooms(id,teaching_building_id,room_no) VALUES('{ids['roomB']}','{ids['building']}','102');
INSERT INTO courses(id,name) VALUES('{ids['course']}','E2E course');
INSERT INTO course_classes(course_id,class_id) VALUES('{ids['course']}','{ids['class']}');
INSERT INTO course_schedules(id,course_id,semester_id,classroom_id,weekday,start_section,end_section) VALUES('{uuid.uuid4()}','{ids['course']}','b0000000-0000-0000-0000-000000000002','{ids['room']}',1,1,2);
INSERT INTO dormitory_areas(id,name) VALUES('{ids['dormArea']}','E2E dorm area');
INSERT INTO dormitory_buildings(id,dormitory_area_id,name) VALUES('{ids['dormBuilding']}','{ids['dormArea']}','E2E dorm building');
INSERT INTO dormitories(id,dormitory_building_id,room_no) VALUES('{ids['dormA']}','{ids['dormBuilding']}','101'),('{ids['dormB']}','{ids['dormBuilding']}','102');
INSERT INTO students(id,student_no,name,grade_id,faculty_id,class_id) VALUES
('{ids['studentA']}','000001','E2E student A','{ids['grade']}','{ids['faculty']}','{ids['class']}'),
('{ids['studentB']}','000002','E2E student B','{ids['grade']}','{ids['faculty']}','{ids['class']}');
UPDATE students SET dormitory_id='{ids['dormA']}' WHERE id='{ids['studentA']}';
UPDATE students SET dormitory_id='{ids['dormB']}' WHERE id='{ids['studentB']}';
INSERT INTO dictionary_items(id,type_id,value,label) SELECT '{uuid.uuid4()}',id,'FLOOR','地面' FROM dictionary_types WHERE code='DORMITORY_HYGIENE_REASON' ON CONFLICT(type_id,value) DO UPDATE SET label=EXCLUDED.label;
INSERT INTO dictionary_items(id,type_id,value,label) SELECT '{uuid.uuid4()}',id,'FLOOR','地面' FROM dictionary_types WHERE code='PUBLIC_DORMITORY_HYGIENE_REASON' ON CONFLICT(type_id,value) DO UPDATE SET label=EXCLUDED.label;
INSERT INTO dictionary_items(id,type_id,value,label) SELECT '{uuid.uuid4()}',id,'FLOOR','地面' FROM dictionary_types WHERE code='CLASSROOM_HYGIENE_REASON' ON CONFLICT(type_id,value) DO UPDATE SET label=EXCLUDED.label;
"""
        run(sql_command('-v', 'ON_ERROR_STOP=1'), input=fixture_sql.encode())
        if os.environ.get('BROWSER_SUITE') == 'classroom-hygiene-import':
            run(sql_command('-v', 'ON_ERROR_STOP=1'), input=f"INSERT INTO classroom_hygiene_areas(id,classroom_id,name) VALUES('{uuid.uuid4()}','{ids['room']}','前排'),('{uuid.uuid4()}','{ids['roomB']}','前排');".encode())



        def start(args, name, cwd=ROOT):
            log_path = temp / (name + '.log')
            service_logs[name] = log_path
            with log_path.open('w') as log:
                process = subprocess.Popen(args, cwd=cwd, env=ENV, stdout=log, stderr=log)
            processes.append(process)
            return process

        storage_port, api_port, web_port = free_port(), free_port(), free_port()
        minio_process = start(['minio', 'server', str(temp / 'objects'), '--address', f'127.0.0.1:{storage_port}', '--console-address', '127.0.0.1:0'], 'minio')
        wait_url(f'http://127.0.0.1:{storage_port}/minio/health/ready')
        ENV['MC_HOST_fixture'] = f"http://{ENV['MINIO_ROOT_USER']}:{ENV['MINIO_ROOT_PASSWORD']}@127.0.0.1:{storage_port}"
        mc = ['mc', '--config-dir', str(temp / 'mc')]
        run(mc + ['mb', 'fixture/four-check-files'])
        run(mc + ['version', 'enable', 'fixture/four-check-files'])
        app_secret = secrets.token_hex(24)
        ENV['MINIO_SECRET_KEY'] = app_secret
        run(mc + ['admin', 'user', 'add', 'fixture', 'browser-app', app_secret])
        policy = temp / 'policy.json'
        policy.write_text((ROOT / 'server/minio/app-policy.json').read_text().replace('BUCKET_PLACEHOLDER', 'four-check-files'))
        run(mc + ['admin', 'policy', 'create', 'fixture', 'browser-policy', str(policy)])
        run(mc + ['admin', 'policy', 'attach', 'fixture', 'browser-policy', '--user', 'browser-app'])
        password, changed_password = secrets.token_hex(20), secrets.token_hex(20)
        PRIVATE_VALUES.extend([password, changed_password])
        database_url = f"postgres://postgres:{ENV['POSTGRES_PASSWORD']}@127.0.0.1:{pg_port}/browser?sslmode=disable" if DB_MODE == 'docker' else f"postgres://{os.environ['USER']}@127.0.0.1:{pg_port}/browser?sslmode=disable"
        phase4_roles = ENV.get('BROWSER_SUITE') == 'phase4-roles'
        template_suite = ENV.get('BROWSER_SUITE') == 'document-templates'
        if template_suite:
            run(sql_command('-v', 'ON_ERROR_STOP=1', '-c', 'CREATE DATABASE document_templates'))
            database_url = database_url.replace('/browser?', '/document_templates?')
            # Seed only the published template and approved case. The other subtests
            # issue extra numbers and replace the live template on this same database.
            subprocess.run(['go', 'test', './internal/store', '-run', '^TestReportOutputSettingsPostgresMigrationAndVersion$/^(published_discipline_template_and_stale_save|approved_case_generates_Word.*)$', '-count=1'],
                           cwd=ROOT / 'server', env=dict(ENV, REPORT_OUTPUT_TEST_DATABASE_URL=database_url,
                           DISCIPLINE_WORD_SAMPLE_PATH=str(OUTPUT / 'discipline-example.docx')), check=True)
        if phase4_roles:
            # Run finalization, replacement, correction and delivery through the real store.
            # The browser then signs in against precisely the database verified by that test.
            run(sql_command('-v', 'ON_ERROR_STOP=1', '-c', 'CREATE DATABASE phase4_roles'))
            database_url = database_url.replace('/browser?', '/phase4_roles?')
            subprocess.run(['go', 'test', './internal/store', '-run', '^TestWeeklyReportVersionWorkflowPostgres$', '-count=1'],
                           cwd=ROOT / 'server', env=dict(ENV, REPORT_WORKFLOW_TEST_DATABASE_URL=database_url), check=True)
        ENV.update(DATABASE_URL=database_url, HTTP_ADDR=f'127.0.0.1:{api_port}', JWT_SECRET=secrets.token_hex(32), BOOTSTRAP_ADMIN_LOGIN='browser-admin', BOOTSTRAP_ADMIN_NAME='浏览器回归管理员', BOOTSTRAP_ADMIN_PASSWORD=password, MINIO_ENDPOINT=f'127.0.0.1:{storage_port}', MINIO_ACCESS_KEY='browser-app', MINIO_SECRET_KEY=app_secret, MINIO_BUCKET='four-check-files', MINIO_USE_TLS='false', MINIO_CONNECT_TIMEOUT='1s', MINIO_OPERATION_TIMEOUT='3s', MINIO_MAX_FILE_SIZE_BYTES='16777216', COOKIE_SECURE='false', TRUSTED_PROXY_CIDRS='')
        # API gets application credentials only, never the MinIO bootstrap credentials.
        for key in ('MINIO_ROOT_USER', 'MINIO_ROOT_PASSWORD', 'MC_HOST_fixture'):
            ENV.pop(key, None)
        run(['go', 'build', '-o', str(temp / 'api'), './cmd/api'], cwd=ROOT / 'server')
        start([str(temp / 'api')], 'api')
        wait_url(f'http://127.0.0.1:{api_port}/health/ready')
        vite = temp / 'vite.mjs'
        vite.write_text('import { createServer } from ' + json.dumps((WEB_ROOT / 'node_modules/vite/dist/node/index.js').as_uri()) + ';\nconst server=await createServer(' + json.dumps({'configFile': str(WEB_ROOT / 'vite.config.ts'), 'root': str(WEB_ROOT), 'server': {'host': '127.0.0.1', 'port': web_port, 'strictPort': True, 'proxy': {'/api': f'http://127.0.0.1:{api_port}'}}}) + '); await server.listen();\n')
        start(['node', str(vite)], 'vite', WEB_ROOT)
        wait_url(f'http://127.0.0.1:{web_port}/login')
        if template_suite:
            cmd = sql_command('-v', 'ON_ERROR_STOP=1')
            cmd[cmd.index('browser')] = 'document_templates'
            run(cmd, input=b"""UPDATE accounts SET must_change_password=false WHERE login_name='browser-admin';
            UPDATE departments SET discipline_scope=discipline_scope||ARRAY['DISCIPLINE_DOCUMENT_TEMPLATE_EDIT','DISCIPLINE_DOCUMENT_EXPORT'] WHERE code='OFFICE';
            INSERT INTO accounts(id,login_name,name,password_hash,status,system_role,account_kind,primary_department_id)
            SELECT gen_random_uuid(),'doc-'||kind,kind,a.password_hash,'ACTIVE','MEMBER','SYSTEM',d.id FROM accounts a
            CROSS JOIN departments d CROSS JOIN unnest(ARRAY['edit','export','excel']) kind WHERE a.login_name='browser-admin' AND d.code='OFFICE';
            INSERT INTO user_org_roles(id,account_id,department_id,organization_role_id,start_at,default_permissions)
            SELECT gen_random_uuid(),a.id,a.primary_department_id,r.id,now(),jsonb_build_object('version',1,'rolePolicies',
              jsonb_build_array(jsonb_build_object('roleCode',r.code,'disciplineActions',CASE a.login_name
              WHEN 'doc-edit' THEN ARRAY['DISCIPLINE_DOCUMENT_TEMPLATE_EDIT']
              WHEN 'doc-export' THEN ARRAY['DISCIPLINE_ARCHIVE_VIEW','DISCIPLINE_DOCUMENT_EXPORT']
              ELSE ARRAY['DISCIPLINE_ARCHIVE_VIEW','DISCIPLINE_ARCHIVE_EXPORT'] END)))
            FROM accounts a JOIN organization_roles r ON r.code='MEMBER' WHERE a.login_name IN ('doc-edit','doc-export','doc-excel');""")
            run(cmd, input=b"""INSERT INTO discipline_cases(semester_id,student_number,group_key,tier_code,
            report_version_id,rule_version_id,accumulated_amount,evidence,status,decision_source,decided_at)
            SELECT semester_id,'ISSUE-'||i,group_key,tier_code,report_version_id,rule_version_id,
            accumulated_amount,evidence,status,decision_source,decided_at-interval '1 day'
            FROM discipline_cases CROSS JOIN generate_series(1,3) i WHERE student_number='APPROVED';""")
            subprocess.run(['node_modules/.bin/playwright', 'test', '-c', 'playwright.midscene.config.ts',
                            'document-template-live.spec.ts', '--workers=1', '--trace=off', '--output', str(ROOT / 'output/midscene/document-template-live')],
                           cwd=WEB_ROOT, env=dict(os.environ, MIDSCENE_BASE_URL=f'http://127.0.0.1:{web_port}',
                           TEMPLATE_GUI_PASSWORD=password), check=True)
            report.update(status='passed', cases=['真实服务逐档模板读取、示例预览、编辑保存与重新加载'])
            raise SystemExit(0)
        if phase4_roles:
            cmd = sql_command('-v', 'ON_ERROR_STOP=1')
            cmd[cmd.index('browser')] = 'phase4_roles'
            run(cmd, input=b"""UPDATE accounts SET password_hash=(SELECT password_hash FROM accounts WHERE login_name='browser-admin'),
                must_change_password=false WHERE login_name IN ('discipline-teacher-in','discipline-teacher-out',
                'discipline-member-in','discipline-member-out','discipline-member-revoke-in','notify-admin');""")
            subprocess.run(['node_modules/.bin/playwright', 'test', '-c', 'playwright.midscene.config.ts',
                            'phase4-roles.spec.ts', '--workers=1', '--trace=off', '--output', str(ROOT / 'output/midscene/phase4-roles')],
                           cwd=WEB_ROOT, env=dict(os.environ, MIDSCENE_BASE_URL=f'http://127.0.0.1:{web_port}',
                           PHASE4_TEST_PASSWORD=password), check=True)
            report.update(status='passed', cases=['规则替换及定稿纠偏', '班级内外模板和个人授权通知与审批'])
            raise SystemExit(0)
        if ENV.get('BROWSER_SUITE') == 'discipline-rule-access':
            run(sql_command('-v', 'ON_ERROR_STOP=1'), input="""
INSERT INTO accounts(id,login_name,name,password_hash,status,system_role,account_kind,primary_department_id)
SELECT gen_random_uuid(), 'rule-'||r.code||'-'||action,r.name,a.password_hash,'ACTIVE','MEMBER','SYSTEM',d.id
FROM accounts a CROSS JOIN departments d CROSS JOIN organization_roles r
CROSS JOIN unnest(ARRAY['VIEW','EDIT','PUBLISH','NONE']) action
WHERE a.login_name='browser-admin' AND d.code='OFFICE' AND r.code IN ('MEMBER','MINISTER','VICE_MINISTER');
INSERT INTO user_org_roles(id,account_id,department_id,organization_role_id,start_at,default_permissions)
SELECT gen_random_uuid(),a.id,a.primary_department_id,r.id,now(),jsonb_build_object('version',1,'rolePolicies',
jsonb_build_array(jsonb_build_object('roleCode',r.code,'disciplineActions',CASE WHEN split_part(a.login_name,'-',3)='NONE'
THEN ARRAY[]::text[] ELSE ARRAY['DISCIPLINE_RULE_'||split_part(a.login_name,'-',3)] END)))
FROM accounts a JOIN organization_roles r ON r.code=split_part(a.login_name,'-',2) WHERE a.login_name LIKE 'rule-%';
INSERT INTO discipline_rule_versions(version,status,created_by) SELECT 1,'DRAFT',id FROM accounts WHERE login_name='browser-admin';
INSERT INTO discipline_rule_groups(version_id,group_key,name,result_unit,sort_order)
SELECT id,'test','测试累计项','次',1 FROM discipline_rule_versions;
INSERT INTO discipline_rule_group_terms(group_id,version_id,inspection_type_id,inspection_type_name,source_unit,operator,conversion_factor,sort_order)
SELECT g.id,g.version_id,i.id,i.name,CASE WHEN i.code='ATTENDANCE_RATE' THEN '学时' ELSE '次' END,'+',1,i.sort_order
FROM discipline_rule_groups g CROSS JOIN inspection_types i WHERE i.enabled;
INSERT INTO discipline_rule_tiers(group_id,code,name,lower_bound,clause_reference,authority_number,teacher_confirmation_required,sort_order)
SELECT id,'NOTICE','通报批评',1,'测试条款','测试〔2026〕1号',true,1 FROM discipline_rule_groups;
""".encode())
            browser_env = dict(ENV, MIDSCENE_BASE_URL=f'http://127.0.0.1:{web_port}', RULE_TEST_PASSWORD=password)
            subprocess.run(['node_modules/.bin/playwright', 'test', '-c', 'playwright.midscene.config.ts',
                            'rule-access.spec.ts', '--workers=1', '--trace=off', '--output', str(ROOT / 'output/rule-access')],
                           cwd=WEB_ROOT, env=browser_env, check=True)
            report.update(status='passed', cases=['办公室三个角色的查看、修改、发布及无授权'])
            raise SystemExit(0)
        if ENV.get('BROWSER_SUITE') == 'midscene-discipline-permissions':
            member_id = str(uuid.uuid4())
            run(sql_command('-v','ON_ERROR_STOP=1'), input=f"""
INSERT INTO accounts(id,login_name,student_no,name,password_hash,status,account_kind,system_role)
SELECT '{member_id}','matrix-member','matrix-member','范围验收委员',password_hash,'ACTIVE','PERSON','MEMBER'
FROM accounts WHERE login_name='browser-admin';
""".encode())
            browser_env = dict(os.environ, MIDSCENE_BASE_URL=f'http://127.0.0.1:{web_port}', MATRIX_TEST_PASSWORD=password, MATRIX_MEMBER_ID=member_id, MATRIX_GRADE_ID=ids['grade'])
            subprocess.run(['node_modules/.bin/playwright', 'test', '-c', 'playwright.midscene.config.ts',
                            'discipline-permissions.spec.ts', '--grep', '真实服务', '--output',
                            str(ROOT / 'output/midscene/discipline-matrix-live'), '--trace=off'],
                           cwd=WEB_ROOT, env=browser_env, check=True)
            report.update(status='passed', cases=['部门处分职责、角色矩阵、重载与归档鉴权'])
            raise SystemExit(0)
        if ENV.get('BROWSER_SUITE') == 'midscene-inbox':
            recipient = 'f0000000-0000-4000-8000-000000000068'
            run(sql_command('-v','ON_ERROR_STOP=1'), input=f"""
INSERT INTO accounts(id,login_name,student_no,name,password_hash,status,account_kind,system_role)
SELECT '{recipient}','demo-recipient','demo-recipient','演示成员',password_hash,'ACTIVE','PERSON','MEMBER'
FROM accounts WHERE login_name='browser-admin';
""".encode())
            browser_env = dict(os.environ, MIDSCENE_BASE_URL=f'http://127.0.0.1:{web_port}',
                               INBOX_ACCOUNT=recipient, INBOX_PASSWORD=password)
            subprocess.run(['node_modules/.bin/playwright','test','-c','playwright.midscene.config.ts',
                            'inbox-live.spec.ts','--output',str(ROOT / 'output/midscene/inbox-live'),'--trace=off'],
                           cwd=WEB_ROOT,env=browser_env,check=True)
            report.update(status='passed',cases=['真实账号角色变更、版本冲突与消息收件隔离'])
            raise SystemExit(0)
        if ENV.get('BROWSER_SUITE') == 'midscene-inbox-enhanced':
            # 一次性库内的虚构收件人与他人账号，日期取北京时间 11-21/23/24，止日含当天。
            recipient = 'f0000000-0000-4000-8000-000000000068'
            foreign = 'f0000000-0000-4000-8000-000000000069'
            run(sql_command('-v', 'ON_ERROR_STOP=1'), input=f"""
INSERT INTO accounts(id,login_name,student_no,name,password_hash,status,account_kind,system_role)
SELECT '{recipient}','demo-recipient','demo-recipient','演示成员',password_hash,'ACTIVE','PERSON','MEMBER'
FROM accounts WHERE login_name='browser-admin';
INSERT INTO accounts(id,login_name,student_no,name,password_hash,status,account_kind,system_role)
SELECT '{foreign}','demo-foreign','demo-foreign','其他成员',password_hash,'ACTIVE','PERSON','MEMBER'
FROM accounts WHERE login_name='browser-admin';
INSERT INTO account_notifications(account_id,category,body,created_at,read_at) VALUES
('{recipient}','organization','较早的部门变更',TIMESTAMPTZ '2026-11-21 01:00:00+00',NULL),
('{recipient}','permission','当天早间的授权变更\n部门：学习部\n角色：指导教师\n动作：授权管理\n检查类型：宿舍卫生、晚归\n操作范围：2026级计算机科学与技术专业1班\n起始时间：2026-11-23 09:00\n截止时间：2027-06-30 23:59',TIMESTAMPTZ '2026-11-23 01:00:00+00',NULL),
('{recipient}','organization','当天夜间的部门变更',TIMESTAMPTZ '2026-11-23 15:00:00+00',NULL),
('{recipient}','permission','已读的授权变更',TIMESTAMPTZ '2026-11-24 01:00:00+00',TIMESTAMPTZ '2026-11-24 02:00:00+00'),
('{foreign}','organization','他人消息不应被修改',TIMESTAMPTZ '2026-11-23 01:00:00+00',NULL);
""".encode())
            browser_env = dict(os.environ, MIDSCENE_BASE_URL=f'http://127.0.0.1:{web_port}',
                               INBOX_ACCOUNT=recipient, INBOX_PASSWORD=password,
                               INBOX_FOREIGN_ACCOUNT=foreign)
            subprocess.run(['node_modules/.bin/playwright', 'test', '-c', 'playwright.midscene.config.ts',
                            'inbox-enhanced.spec.ts', '--output', str(ROOT / 'output/midscene/inbox-enhanced'), '--trace=off'],
                           cwd=WEB_ROOT, env=browser_env, check=True)
            report.update(status='passed', cases=['顶栏铃铛悬停/触屏/Escape、日期与类型筛选、排序分页、批量已读越权原子失败与幂等'])
            raise SystemExit(0)
        if ENV.get('BROWSER_SUITE') == 'midscene-inbox-detail':
            # 同一批虚构消息外追加 25 条，覆盖 808px 分栏、390px 单栏与翻页不串旧记录。
            recipient = 'f0000000-0000-4000-8000-000000000068'
            foreign = 'f0000000-0000-4000-8000-000000000069'
            run(sql_command('-v', 'ON_ERROR_STOP=1'), input=f"""
INSERT INTO accounts(id,login_name,student_no,name,password_hash,status,account_kind,system_role)
SELECT '{recipient}','demo-recipient','demo-recipient','演示成员',password_hash,'ACTIVE','PERSON','MEMBER'
FROM accounts WHERE login_name='browser-admin';
INSERT INTO accounts(id,login_name,student_no,name,password_hash,status,account_kind,system_role)
SELECT '{foreign}','demo-foreign','demo-foreign','其他成员',password_hash,'ACTIVE','PERSON','MEMBER'
FROM accounts WHERE login_name='browser-admin';
INSERT INTO account_notifications(account_id,category,body,created_at,read_at) VALUES
('{recipient}','organization','较早的部门变更',TIMESTAMPTZ '2026-11-21 01:00:00+00',NULL),
('{recipient}','permission','当天早间的授权变更',TIMESTAMPTZ '2026-11-23 01:00:00+00',NULL),
('{recipient}','organization','当天夜间的部门变更',TIMESTAMPTZ '2026-11-23 15:00:00+00',NULL),
('{recipient}','permission','已读的授权变更',TIMESTAMPTZ '2026-11-24 01:00:00+00',TIMESTAMPTZ '2026-11-24 02:00:00+00'),
('{foreign}','organization','他人消息不应被修改',TIMESTAMPTZ '2026-11-23 01:00:00+00',NULL);
INSERT INTO account_notifications(account_id,category,body,created_at,read_at)
SELECT '{recipient}','organization','分页消息 '||n,
       TIMESTAMPTZ '2026-11-22 01:00:00+00' + (n || ' minutes')::interval, NULL
FROM generate_series(1,25) n;
""".encode())
            browser_env = dict(os.environ, MIDSCENE_BASE_URL=f'http://127.0.0.1:{web_port}',
                               INBOX_ACCOUNT=recipient, INBOX_PASSWORD=password,
                               INBOX_FOREIGN_ACCOUNT=foreign)
            subprocess.run(['node_modules/.bin/playwright', 'test', '-c', 'playwright.midscene.config.ts',
                            'inbox-detail.spec.ts', '--output', str(ROOT / 'output/midscene/inbox-detail'), '--trace=off'],
                           cwd=WEB_ROOT, env=browser_env, check=True)
            report.update(status='passed', cases=['808/390px 分栏详情、读写分离、键盘与批量互不干扰、筛选翻页不串旧记录、越权与失败重试'])
            raise SystemExit(0)
        if ENV.get('BROWSER_SUITE') == 'midscene-cross-department':
            run(sql_command('-v', 'ON_ERROR_STOP=1'), input=b"""
INSERT INTO department_inspection_scopes(department_id,inspection_type_id,enabled,can_enter,can_view,can_review,can_manage,can_export)
SELECT d.id,i.id,true,true,true,true,true,false FROM departments d CROSS JOIN inspection_types i
WHERE d.code IN ('STUDY','DORMITORY','SPORTS') AND i.code='ATTENDANCE_RATE'
ON CONFLICT(department_id,inspection_type_id) DO UPDATE SET enabled=true,can_enter=true,can_view=true,can_review=true,can_manage=true;
INSERT INTO accounts(id,login_name,name,password_hash,status,account_kind,system_role,is_super_admin,must_change_password,primary_department_id)
SELECT gen_random_uuid(),'gui-'||d.code,'GUI-'||d.code,a.password_hash,'ACTIVE','SYSTEM','MEMBER',false,false,d.id
FROM departments d CROSS JOIN accounts a WHERE a.login_name='browser-admin' AND d.code IN ('STUDY','DORMITORY','SPORTS');
INSERT INTO user_org_roles(id,account_id,department_id,organization_role_id,start_at,default_permissions)
SELECT gen_random_uuid(),a.id,a.primary_department_id,r.id,now(),jsonb_build_object('version',1) FROM accounts a CROSS JOIN organization_roles r
WHERE a.login_name LIKE 'gui-%' AND r.code='MEMBER';
INSERT INTO user_permission_rules(id,account_id,source_department_id,action,effect,source_type,inspection_type_id,note,enabled,created_by)
SELECT gen_random_uuid(),a.id,a.primary_department_id,action,'ALLOW','USER_RULE',i.id,'GUI fixture',true,admin.id
FROM accounts a CROSS JOIN accounts admin CROSS JOIN inspection_types i CROSS JOIN
unnest(ARRAY['INSPECTION_VIEW','INSPECTION_ENTER','INSPECTION_MANAGE','INSPECTION_REVIEW']) action
WHERE admin.login_name='browser-admin' AND a.login_name LIKE 'gui-%' AND i.code='ATTENDANCE_RATE';
INSERT INTO accounts(id,login_name,name,password_hash,status,account_kind,system_role,is_super_admin,must_change_password)
SELECT gen_random_uuid(),v.login,v.login,a.password_hash,'ACTIVE','SYSTEM','ADMIN',v.super,false
FROM accounts a CROSS JOIN (VALUES ('audit-admin-a',false),('audit-admin-b',false),('audit-super',true)) v(login,super)
WHERE a.login_name='browser-admin';
INSERT INTO user_permission_rules(id,account_id,action,effect,source_type,inspection_type_id,note,enabled,created_by)
SELECT gen_random_uuid(),a.id,action,'ALLOW','USER_RULE',i.id,'admin regression',true,admin.id
FROM accounts a CROSS JOIN accounts admin CROSS JOIN inspection_types i CROSS JOIN
unnest(ARRAY['INSPECTION_ENTER','INSPECTION_MANAGE','INSPECTION_VIEW']) action
WHERE a.login_name IN ('audit-admin-a','audit-admin-b') AND admin.login_name='browser-admin' AND i.code='ATTENDANCE_RATE';
""")
            fixture.update(class24=str(uuid.uuid4()), student24=str(uuid.uuid4()))
            grade24 = str(uuid.uuid4())
            run(sql_command('-v','ON_ERROR_STOP=1'), input=f"""
INSERT INTO grades(id,name) VALUES('{grade24}','2024级');
INSERT INTO classes(id,name,grade_id,faculty_id,major_id,enrolled_size)
VALUES('{fixture['class24']}','E2E 24 class','{grade24}','{ids['faculty']}','{ids['major']}',1);
INSERT INTO students(id,student_no,name,grade_id,faculty_id,class_id)
VALUES('{fixture['student24']}','000024','E2E 24','{grade24}','{ids['faculty']}','{fixture['class24']}');
INSERT INTO course_classes(course_id,class_id) VALUES('{ids['course']}','{fixture['class24']}');
UPDATE user_permission_rules SET operation_ranges=jsonb_build_array(jsonb_build_object('gradeId','{ids['grade']}'::text))
WHERE account_id=(SELECT id FROM accounts WHERE login_name='gui-DORMITORY')
AND action IN ('INSPECTION_MANAGE','INSPECTION_ENTER');
""".encode())
            run_env = dict(os.environ, MIDSCENE_BASE_URL=f'http://127.0.0.1:{web_port}',
                           CROSS_DEPT_FIXTURE=json.dumps(fixture), CROSS_DEPT_PASSWORD=password)
            subprocess.run(['node_modules/.bin/playwright', 'test', '-c', 'playwright.midscene.config.ts',
                            'cross-department.spec.ts', '--trace=off'], cwd=WEB_ROOT, env=run_env, check=True)
            report.update(status='passed', cases=['Midscene cross-department submission and review'])
            raise SystemExit(0)
        config = temp / 'cli.json'
        config.write_text(json.dumps({'browser': {'browserName': 'chromium', 'launchOptions': {'channel': 'chrome', 'headless': True}, 'contextOptions': {'viewport': {'width': 1440, 'height': 1000}}}, 'outputDir': str(OUTPUT)}))
        cli('open', f'http://127.0.0.1:{web_port}/login', '--config', str(config))
        session_open = True
        (OUTPUT / 'initial-snapshot.txt').write_text(cli('snapshot'))
        # No traces or raw CLI output are retained while entering disposable secrets.
        login = temp / 'login.js'
        login.write_text('''async (page) => {
  const messageContextWarnings = [];
  page.on('console', message => {
    if (message.type() === 'error' && message.text().includes('Static function can not consume context')) messageContextWarnings.push(message.text());
  });
  const logo = page.locator('.auth-combination-logo');
  await logo.waitFor();
  if (await logo.getAttribute('src') !== '/assets/brand/combination-logo.png' || !(await logo.evaluate(image => image.complete && image.naturalWidth > 0))) throw new Error('Login brand logo did not load');
  const icon = page.locator('link[rel="icon"]');
  const origin = page.url().split('/').slice(0, 3).join('/');
  if (await icon.getAttribute('href') !== '/logo.png' || !(await page.request.get(origin + '/logo.png')).ok()) throw new Error('Browser icon did not load');
  for (const asset of ['/assets/backgrounds/auth-background.png', '/assets/backgrounds/login-visual.png', '/assets/backgrounds/register-visual.png', '/assets/characters/account-avatar.png']) {
    const response = await page.request.get(origin + asset);
    if (!response.ok() || !response.headers()['content-type']?.startsWith('image/')) throw new Error('Static asset did not load: ' + asset);
  }
  await page.getByRole('textbox', {name:'账号', exact:true}).fill('browser-admin');
  await page.getByLabel('密码', {exact:true}).fill(PASSWORD);
  await page.getByRole('button', {name:/登\s*录/}).click();
  await page.getByRole('heading', {name:'首次登录，请修改密码'}).waitFor();
  await page.getByLabel('当前密码', {exact:true}).fill(PASSWORD);
  await page.getByLabel('新密码', {exact:true}).fill(CHANGED);
  await page.getByLabel('确认新密码', {exact:true}).fill(CHANGED);
  await page.getByRole('button', {name:'更新密码'}).click();
  await page.waitForURL('**/login');
  await page.getByText('密码已更新，请重新登录').waitFor();
  if (messageContextWarnings.length) throw new Error('Password change emitted an Ant Design static message context warning');
  await page.getByRole('textbox', {name:'账号', exact:true}).fill('browser-admin');
  await page.getByLabel('密码', {exact:true}).fill(CHANGED);
  await page.getByRole('button', {name:/登\s*录/}).click();
  await page.getByRole('group', {name:'当前工作上下文'}).waitFor();
  return 'login, mandatory password change and relogin passed';
}'''.replace('PASSWORD', json.dumps(password)).replace('CHANGED', json.dumps(changed_password)))
        cli('run-code', '--filename', str(login))
        report['cases'].append('真实登录、首次改密、重新登录')
        print('PASS: login and password change', flush=True)
        if ENV.get('BROWSER_SUITE') == 'header-responsive':
            payload = json.loads(cli('--raw', 'run-code', '--filename', str(WEB_ROOT / 'e2e/header-responsive.js')))
            report['cases'] += payload['cases']
            report.update(status='passed', browserVersion=payload['browserVersion'])
            raise SystemExit(0)
        if ENV.get('BROWSER_SUITE') == 'fixed-grade-template':
            script = temp / 'fixed-grade-template.js'
            outside_class = str(uuid.uuid4())
            outside_grade = str(uuid.uuid4())
            run(sql_command('-v','ON_ERROR_STOP=1'), input=f"INSERT INTO grades(id,name) VALUES('{outside_grade}','2025级'); INSERT INTO classes(id,name,grade_id,faculty_id,major_id) VALUES('{outside_class}','范围外班级','{outside_grade}','{ids['faculty']}','{ids['major']}');".encode())
            script.write_text((WEB_ROOT / 'e2e/fixed-grade-template.js').read_text().replace('__FIXTURE__',json.dumps(dict(fixture, authPassword=changed_password, outsideClass=outside_class))))
            payload = json.loads(cli('--raw', 'run-code', '--filename', str(script)))
            report.update(status='passed', browserVersion=payload['browserVersion'], cases=payload['cases'])
            print(payload, flush=True)
            raise SystemExit(0)
        if ENV.get('BROWSER_SUITE') == 'teacher-adaptation':
            run(sql_command('-v', 'ON_ERROR_STOP=1'), input="INSERT INTO grades(id,name) VALUES('d0000000-0000-0000-0000-000000000096','2024级');".encode())
            run(sql_command('-v', 'ON_ERROR_STOP=1'), input=f"INSERT INTO classes(id,name,grade_id,faculty_id,enrolled_size) VALUES('d0000000-0000-0000-0000-000000000097','验收二班','{ids['grade']}','{ids['faculty']}',2);".encode())
            run(sql_command('-v', 'ON_ERROR_STOP=1'), input="INSERT INTO accounts(id,student_no,login_name,name,password_hash,status,system_role) VALUES('d0000000-0000-0000-0000-000000000099','pending-browser','pending-browser','验收待授予账号','test-only','ACTIVE','MEMBER'); INSERT INTO user_org_roles(id,account_id,department_id,organization_role_id) SELECT 'd0000000-0000-0000-0000-000000000098','d0000000-0000-0000-0000-000000000099',d.id,r.id FROM departments d CROSS JOIN organization_roles r WHERE d.code='STUDY' AND r.code='TEACHER';".encode())
            teacher_fixture = dict(fixture, authPassword=changed_password, outputDir=str(OUTPUT))
            script = temp / 'teacher-adaptation.js'
            script.write_text((WEB_ROOT / 'e2e/teacher-adaptation.js').read_text().replace('__FIXTURE__', json.dumps(teacher_fixture, ensure_ascii=False)))
            payload = json.loads(cli('--raw', 'run-code', '--filename', str(script)))
            (OUTPUT / 'teacher-adaptation.json').write_text(json.dumps(payload, ensure_ascii=False, indent=2))
            report['suites'] = {'teacher-adaptation': payload}
            report['cases'] += payload['cases']
            report['browserVersion'] = payload['browserVersion']
            report['browserErrors'] = payload['browserErrors']
            report['faultInjection'] = payload['faultInjection']
            report['status'] = 'passed'
            raise SystemExit(0)
        if ENV.get('BROWSER_SUITE') == 'academic-week-import':
            fixture['malformedAcademicWeekImportFile'] = str(temp / 'academic-week-corrupt.xlsx')
            fixture['invalidAcademicWeekImportFile'] = str(temp / 'academic-week-invalid.xlsx')
            fixture['validAcademicWeekImportFile'] = str(temp / 'academic-week-valid.xlsx')
            write_academic_week_import_workbook(fixture['malformedAcademicWeekImportFile'], 1, fixture['importDate'], fixture['importDate'], template_code='WRONG_TEMPLATE')
            write_academic_week_import_workbook(fixture['invalidAcademicWeekImportFile'], 0, fixture['importDate'], fixture['importDate'])
            write_academic_week_import_workbook(fixture['validAcademicWeekImportFile'], 1, fixture['importDate'], fixture['importDate'])
            suite = temp / 'academic-week-import.js'
            suite.write_text((WEB_ROOT / 'e2e/academic-week-import.js').read_text().replace('__FIXTURE__', json.dumps(fixture, ensure_ascii=False)))
            payload = json.loads(cli('--raw', 'run-code', '--filename', str(suite)))
            (OUTPUT / 'academic-week-import.json').write_text(json.dumps(payload, ensure_ascii=False, indent=2))
            report['suites'] = {'academic-week-import': payload}
            report['cases'] += payload['cases']
            report['browserVersion'] = payload['browserVersion']
            report['browserErrors'] = payload['browserErrors']
            batch_counts = run(sql_command('-tAc', "SELECT count(*) FILTER (WHERE status='PREVIEW_HAS_ERRORS'),count(*) FILTER (WHERE status='PREVIEW_READY'),count(*) FILTER (WHERE status='CONFIRMED') FROM academic_week_import_batches"), text=True).stdout.strip()
            if batch_counts != '1|1|1':
                raise RuntimeError('Academic week import batch states mismatch: ' + batch_counts)
            failed_source_count = run(sql_command('-tAc', "SELECT count(*) FROM files WHERE original_name='academic-week-corrupt.xlsx' AND status='FAILED' AND failure_code='ORPHANED_IMPORT_SOURCE' AND object_removed_at IS NOT NULL"), text=True).stdout.strip()
            if failed_source_count != '1':
                raise RuntimeError('Unbound malformed workbook source was not discarded: ' + failed_source_count)
            week_count = run(sql_command('-tAc', "SELECT count(*) FROM semester_weeks WHERE semester_id='b0000000-0000-0000-0000-000000000002' AND week_no=1"), text=True).stdout.strip()
            if week_count != '1':
                raise RuntimeError('Confirmed academic week was not persisted exactly once: ' + week_count)
            audit_counts = run(sql_command('-tAc', "SELECT count(*) FILTER (WHERE action='IMPORT_BATCH_PREVIEWED' AND resource_type='academic_week_import_batch'),count(*) FILTER (WHERE action='IMPORT_BATCH_CONFIRMED' AND resource_type='academic_week_import_batch'),count(*) FILTER (WHERE action='ACADEMIC_CALENDAR_CHANGED' AND resource_type='semesterWeek') FROM audit_logs"), text=True).stdout.strip()
            if audit_counts != '3|1|1':
                raise RuntimeError('Academic week import audit counts mismatch: ' + audit_counts)
            report['cases'].append('PostgreSQL 隔离库确认新增一个周次并写入预览、确认及周次审计')
            report['status'] = 'passed'
            print('PASS: academic-week-import', flush=True)
            raise SystemExit(0)
        if ENV.get('BROWSER_SUITE') in ('department-submission', 'submission-routing'):
            suite_name = ENV['BROWSER_SUITE']
            fixture.update(authPassword=changed_password, matrixPassword=secrets.token_hex(20))
            PRIVATE_VALUES.append(fixture['matrixPassword'])
            suite = temp / (suite_name + '.js')
            suite.write_text((WEB_ROOT / 'e2e' / (suite_name + '.js')).read_text().replace('__FIXTURE__', json.dumps(fixture, ensure_ascii=False)).replace('__OUTPUT__', json.dumps(str(OUTPUT))))
            payload = json.loads(cli('--raw', 'run-code', '--filename', str(suite)))
            (OUTPUT / (suite_name + '.json')).write_text(json.dumps(payload, ensure_ascii=False, indent=2))
            report['suites'] = {suite_name: payload}
            report['cases'] += payload['cases']
            report['browserVersion'] = payload['browserVersion']
            report['browserErrors'] = payload['browserErrors']
            report['faultInjection'] = payload.get('faultInjection', [])
            report['status'] = 'passed'
            print('PASS:', suite_name, flush=True)
            raise SystemExit(0)
        if ENV.get('BROWSER_SUITE') == 'master-data-import':
            fixture['invalidMasterDataImportFile'] = str(temp / 'master-data-malformed.xlsx')
            Path(fixture['invalidMasterDataImportFile']).write_bytes(b'not a workbook')
            fixture['studentImportFile'] = str(temp / 'master-data-student.xlsx')
            fixture['studentNo'] = 'AUTO' + RUN_ID.upper()
            write_student_import_workbook(fixture['studentImportFile'], fixture['studentNo'])
            suite = temp / 'master-data-import.js'
            suite.write_text((WEB_ROOT / 'e2e/master-data-import.js').read_text().replace('__FIXTURE__', json.dumps(fixture, ensure_ascii=False)))
            payload = json.loads(cli('--raw', 'run-code', '--filename', str(suite)))
            (OUTPUT / 'master-data-import.json').write_text(json.dumps(payload, ensure_ascii=False, indent=2))
            report['suites'] = {'master-data-import': payload}
            report['cases'] += payload['cases']
            report['browserVersion'] = payload['browserVersion']
            report['browserErrors'] = payload['browserErrors']
            counts = run(sql_command('-tAc', "SELECT count(*),count(*) FILTER (WHERE status='FAILED'),count(*) FILTER (WHERE object_removed_at IS NOT NULL) FROM files WHERE original_name='master-data-malformed.xlsx'"), text=True).stdout.strip()
            if counts != '1|1|1':
                raise RuntimeError('Malformed master-data upload source compensation mismatch: ' + counts)
            report['cases'].append('无效工作簿被拒绝后，PostgreSQL 记录失败状态且 MinIO 对象已清理')
            student_count = run(sql_command('-tAc', f"SELECT count(*) FROM students WHERE student_no='{fixture['studentNo']}'"), text=True).stdout.strip()
            if student_count != '1':
                raise RuntimeError('Confirmed student import did not persist exactly one student: ' + student_count)
            report['cases'].append('HTTP 环境 crypto.randomUUID 缺失时，学生确认仍发送接口、显示加载并写入隔离数据库')
            report['status'] = 'passed'
            print('PASS: master-data-import', flush=True)
            raise SystemExit(0)
        if ENV.get('AUTH_NAVIGATION_DIAGNOSTIC') == '1':
            auth_fixture = dict(fixture, authPassword=changed_password)
            diagnostic = temp / 'auth-navigation.js'
            diagnostic.write_text((WEB_ROOT / 'e2e/auth-navigation-diagnostic.js').read_text().replace('__FIXTURE__', json.dumps(auth_fixture)))
            payload = json.loads(cli('--raw', 'run-code', '--filename', str(diagnostic)))
            report['authNavigation'] = payload
            report['browserVersion'] = payload['browserVersion']
            report['cases'] += payload['cases']
            report['faultInjection'] = payload.get('faultInjection', [])
            counts = run(sql_command('-tAc', "SELECT count(*) FILTER (WHERE revoked_at IS NULL),count(*) FILTER (WHERE revoked_at IS NOT NULL) FROM refresh_sessions"), text=True).stdout.strip()
            report['sessionCountsActiveRevoked'] = counts
            report['status'] = 'diagnostic-complete'
            raise SystemExit(0)
        source = (WEB_ROOT / 'e2e/calendar-regression.js').read_text()
        script = temp / 'calendar.js'
        script.write_text(source.replace('__FIXTURE__', json.dumps(fixture, ensure_ascii=False)).replace('__OUTPUT__', json.dumps(str(OUTPUT))))
        result = cli('--raw', 'run-code', '--filename', str(script))
        (OUTPUT / 'calendar-result.txt').write_text(result)
        payload = json.loads(result)
        if payload.get('marker') != 'CALENDAR_REGRESSION_PASSED':
            raise RuntimeError('Browser regression did not return its completion marker')
        report['browserVersion'] = payload['browserVersion']
        report['faultInjection'] = payload['faultInjection']
        report['browserErrors'] = payload['browserErrors']
        report['knownWarnings'] = payload['knownWarnings']
        report['unexpectedConsoleErrors'] = payload['unexpectedConsoleErrors']
        report['status'] = 'passed'
        report['cases'] += ['学年名单选择专业、年级和班级，保存及重开回显', '学年/学期/周次新建关闭后首次编辑与重新打开', '周次 A/B 切换不串值', '真实 409 冲突保留输入并修正重试', '保存立即更新当前工作周及临时周选项', '注入 500/异常响应的安全提示与保留输入', '重载后真实数据库持久化结果']
        (OUTPUT / 'final-snapshot.txt').write_text(cli('snapshot'))
        print('PASS: calendar browser regression', flush=True)
        def browser_suite(name):
            script = temp / (name + '.js')
            script.write_text((WEB_ROOT / 'e2e' / (name + '.js')).read_text().replace('__FIXTURE__', json.dumps(fixture, ensure_ascii=False)).replace('__OUTPUT__', json.dumps(str(OUTPUT))))
            payload = json.loads(cli('--raw', 'run-code', '--filename', str(script)))
            (OUTPUT / (name + '.json')).write_text(json.dumps(payload, ensure_ascii=False, indent=2))
            report.setdefault('suites', {})[name] = payload
            report['cases'] += payload['cases']
            report['faultInjection'] += payload.get('faultInjection', [])
            report['browserErrors'] += payload.get('browserErrors', [])
            print('PASS: ' + name, flush=True)
            return payload

        if os.environ.get('BROWSER_SUITE') == 'evening-self-study':
            actors = {
                'entry': ('evening-browser-entry', str(uuid.uuid4()), '晚自习浏览器录入成员', '10000000-0000-0000-0000-000000000002', '20000000-0000-0000-0000-000000000004'),
                'reviewer': ('evening-browser-reviewer', str(uuid.uuid4()), '晚自习浏览器审核部长', '10000000-0000-0000-0000-000000000002', '20000000-0000-0000-0000-000000000002'),
                'outsider': ('evening-browser-outsider', str(uuid.uuid4()), '晚自习浏览器无权成员', '10000000-0000-0000-0000-000000000004', '20000000-0000-0000-0000-000000000004'),
            }
            account_values = ',\n'.join(
                f"('{account_id}'::uuid,'{login_name}','{display_name}','{department_id}'::uuid)"
                for login_name, account_id, display_name, department_id, _ in actors.values())
            role_values = ',\n'.join(
                f"('{uuid.uuid4()}'::uuid,'{account_id}'::uuid,'{department_id}'::uuid,'{role_id}'::uuid)"
                for _, account_id, _, department_id, role_id in actors.values())
            entry_id = actors['entry'][1]
            reviewer_id = actors['reviewer'][1]
            admin_id = run(sql_command('-tAc', "SELECT id FROM accounts WHERE login_name='browser-admin'"), text=True).stdout.strip()
            run(sql_command('-v', 'ON_ERROR_STOP=1'), input=f"""
INSERT INTO accounts(id,login_name,name,password_hash,status,account_kind,system_role,is_super_admin,must_change_password,primary_department_id)
SELECT fixture.account_id,fixture.login_name,fixture.display_name,source.password_hash,'ACTIVE','SYSTEM','MEMBER',false,false,fixture.department_id
FROM accounts source CROSS JOIN (VALUES {account_values}) AS fixture(account_id,login_name,display_name,department_id)
WHERE source.login_name='browser-admin';
INSERT INTO user_org_roles(id,account_id,department_id,organization_role_id)
VALUES {role_values};
INSERT INTO department_inspection_scopes(department_id,inspection_type_id,enabled,can_enter,can_view,can_review,can_export)
SELECT '10000000-0000-0000-0000-000000000002',id,true,true,true,true,false
FROM inspection_types WHERE code='EVENING_SELF_STUDY'
ON CONFLICT(department_id,inspection_type_id) DO UPDATE
SET enabled=true,can_enter=true,can_view=true,can_review=true,can_export=false;
INSERT INTO user_permission_rules(id,account_id,action,effect,source_type,inspection_type_id,note,enabled,created_by)
SELECT '{uuid.uuid4()}', '{reviewer_id}', 'INSPECTION_ENTER', 'DENY', 'USER_RULE', id, 'isolated evening reviewer cannot enter', true, '{admin_id}'
FROM inspection_types WHERE code='EVENING_SELF_STUDY';
""".encode())
            fixture.update(
                authPassword=changed_password,
                semesterId='b0000000-0000-0000-0000-000000000002',
                weekId='b0000000-0000-0000-0000-000000000003',
                eveningActors={
                    'entry': actors['entry'][0],
                    'reviewer': actors['reviewer'][0],
                    'outsider': actors['outsider'][0],
                    'departmentId': '10000000-0000-0000-0000-000000000002',
                    'inspectionTypeId': run(sql_command('-tAc', "SELECT id FROM inspection_types WHERE code='EVENING_SELF_STUDY'"), text=True).stdout.strip(),
                },
            )
            payload = browser_suite('evening-self-study')
            if payload.get('browserErrors'):
                raise RuntimeError('Evening self-study browser reported uncaught errors')
            persisted = run(sql_command('-tAc', """
SELECT count(*) FILTER (WHERE r.status='CONFIRMED' AND b.status='CONFIRMED'),
       count(*) FILTER (WHERE d.period_text='9-10' AND d.absence_hours IS NULL AND d.penalty_hours IS NULL AND d.penalty_count=d.penalty_multiplier),
       count(*) FILTER (WHERE c.record_id IS NULL)
FROM inspection_records r
JOIN inspection_types t ON t.id=r.inspection_type_id AND t.code='EVENING_SELF_STUDY'
JOIN evening_self_study_details d ON d.record_id=r.id
LEFT JOIN department_submissions b ON b.id=r.submission_id
LEFT JOIN attendance_details c ON c.record_id=r.id
WHERE r.remark='晚自习专属浏览器验收' AND r.deleted_at IS NULL
"""), text=True).stdout.strip()
            if persisted != '1|1|1':
                raise RuntimeError('Evening self-study confirmation persistence mismatch: ' + persisted)
            report['cases'].append('一次性 PostgreSQL 持久化核对：晚自习记录及批次已确认、固定节次和计入次数有效且无课程详情')
            report['status'] = 'passed'
            raise SystemExit(0)

        if os.environ.get('BROWSER_SUITE') == 'weekly-report-obligation-flow':
            weekly_report_actors = {
                'manager': ('reporting-weekly-obligation-manager', '浏览器逐周应交管理员', '10000000-0000-0000-0000-000000000001'),
                'submitter': ('reporting-weekly-zero-submitter', '浏览器零记录提交人', '10000000-0000-0000-0000-000000000002'),
                'reviewer': ('reporting-weekly-zero-reviewer', '浏览器零记录审核人', '10000000-0000-0000-0000-000000000002'),
            }
            weekly_report_user_ids = {name: str(uuid.uuid4()) for name in weekly_report_actors}
            account_values = ',\n'.join(
                f"('{weekly_report_user_ids[name]}'::uuid,'{login_name}','{display_name}','{department_id}'::uuid)"
                for name, (login_name, display_name, department_id) in weekly_report_actors.items())
            manager_id, reviewer_id = weekly_report_user_ids['manager'], weekly_report_user_ids['reviewer']
            run(sql_command('-v', 'ON_ERROR_STOP=1'), input=f"""
INSERT INTO accounts(id,login_name,name,password_hash,status,account_kind,system_role,is_super_admin,must_change_password,primary_department_id)
SELECT fixture.account_id,fixture.login_name,fixture.display_name,source.password_hash,'ACTIVE','SYSTEM','MEMBER',false,false,fixture.department_id
FROM accounts source CROSS JOIN (VALUES {account_values}) AS fixture(account_id,login_name,display_name,department_id)
WHERE source.login_name='browser-admin';
INSERT INTO user_permission_rules(id,account_id,action,effect,source_type,source_department_id,note,enabled,created_by)
VALUES(gen_random_uuid(),'{manager_id}','REPORT_VIEW','ALLOW','USER_RULE','10000000-0000-0000-0000-000000000001',
 'isolated weekly summary viewer',true,(SELECT id FROM accounts WHERE login_name='browser-admin'));
INSERT INTO user_org_roles(id,account_id,department_id,organization_role_id,start_at,template_version,default_permissions) VALUES
	('{uuid.uuid4()}','{manager_id}','10000000-0000-0000-0000-000000000001','20000000-0000-0000-0000-000000000002',now(),1,'{{"version":1}}'::jsonb),
	('{uuid.uuid4()}','{reviewer_id}','10000000-0000-0000-0000-000000000002','20000000-0000-0000-0000-000000000002',now(),1,'{{"version":1}}'::jsonb);
INSERT INTO department_inspection_scopes(department_id,inspection_type_id,enabled,can_enter,can_view,can_review)
VALUES('10000000-0000-0000-0000-000000000002','30000000-0000-0000-0000-000000000001',true,true,true,true)
ON CONFLICT(department_id,inspection_type_id) DO UPDATE
SET enabled=true,can_enter=true,can_view=true,can_review=true;
INSERT INTO user_permission_rules(id,account_id,action,effect,source_type,inspection_type_id,source_department_id,note,enabled,created_by)
SELECT gen_random_uuid(),'{reviewer_id}','INSPECTION_REVIEW','ALLOW','USER_RULE',id,
 '10000000-0000-0000-0000-000000000002','full department review line',true,
 (SELECT id FROM accounts WHERE login_name='browser-admin') FROM inspection_types WHERE code='ATTENDANCE_RATE';
INSERT INTO user_permission_rules(id,account_id,action,effect,source_type,inspection_type_id,source_department_id,note,enabled,created_by)
SELECT gen_random_uuid(),'{reviewer_id}','INSPECTION_VIEW','DENY','USER_RULE',id,
 '10000000-0000-0000-0000-000000000002','reviewer cannot read inspection records',true,
 (SELECT id FROM accounts WHERE login_name='browser-admin') FROM inspection_types WHERE code='ATTENDANCE_RATE';
""".encode())
            fixture['weeklyReport'] = {
                'manager': weekly_report_actors['manager'][0],
                'submitter': weekly_report_actors['submitter'][0],
                'reviewer': weekly_report_actors['reviewer'][0],
                'semesterId': 'b0000000-0000-0000-0000-000000000002',
                'weekId': 'b0000000-0000-0000-0000-000000000003',
                'departmentId': '10000000-0000-0000-0000-000000000002',
                'inspectionTypeId': '30000000-0000-0000-0000-000000000001',
            }
            fixture['authPassword'] = changed_password
            browser_suite('weekly-report-obligation-flow')
            report['status'] = 'passed'
            raise SystemExit(0)

        if os.environ.get('BROWSER_SUITE') in ('weekly-report-summary', 'weekly-report-correction', 'weekly-report-permissions', 'weekly-report-batch-correction'):
            actor = run(sql_command('-tAc', "SELECT id FROM accounts WHERE login_name='browser-admin'"), text=True).stdout.strip()
            actor = str(uuid.UUID(actor))
            # Add enough confirmed records for the batch regression to cross a real page boundary.
            extra_record_ids = [str(uuid.uuid4()) for _ in range(21)] if os.environ.get('BROWSER_SUITE') == 'weekly-report-batch-correction' else []
            extra_revision_ids = ''.join(f",'{record_id}'::uuid" for record_id in extra_record_ids)
            run(sql_command('-v', 'ON_ERROR_STOP=1'), input=f"""
INSERT INTO department_submissions
 (id,semester_id,week_id,department_id,inspection_type_id,status,revision_no,created_by,submitted_by,reviewed_by,request_fingerprint,submitted_at,reviewed_at)
VALUES
 ('c0000000-0000-0000-0000-000000000001','b0000000-0000-0000-0000-000000000002','b0000000-0000-0000-0000-000000000003','10000000-0000-0000-0000-000000000002','30000000-0000-0000-0000-000000000001','CONFIRMED',2,'{actor}','{actor}','{actor}',repeat('a',64),now(),now()),
 ('c0000000-0000-0000-0000-000000000004','b0000000-0000-0000-0000-000000000002','b0000000-0000-0000-0000-000000000003',NULL,'30000000-0000-0000-0000-000000000001','CONFIRMED',1,'{actor}','{actor}','{actor}',repeat('b',64),now(),now());
INSERT INTO department_submission_revisions(id,submission_id,revision_no,submitted_by,record_ids,records_snapshot)
VALUES
 ('c0000000-0000-0000-0000-000000000002','c0000000-0000-0000-0000-000000000001',1,'{actor}',ARRAY['c0000000-0000-0000-0000-000000000003'::uuid],'[{{"id":"c0000000-0000-0000-0000-000000000003"}}]'::jsonb),
 ('c0000000-0000-0000-0000-000000000008','c0000000-0000-0000-0000-000000000001',2,'{actor}',ARRAY['c0000000-0000-0000-0000-000000000003'::uuid,'c0000000-0000-0000-0000-000000000009'::uuid{extra_revision_ids}],'[{{"id":"c0000000-0000-0000-0000-000000000003"}},{{"id":"c0000000-0000-0000-0000-000000000009"}}]'::jsonb),
 ('c0000000-0000-0000-0000-000000000005','c0000000-0000-0000-0000-000000000004',1,'{actor}',ARRAY['c0000000-0000-0000-0000-000000000006'::uuid,'c0000000-0000-0000-0000-000000000007'::uuid],'[{{"id":"c0000000-0000-0000-0000-000000000006"}},{{"id":"c0000000-0000-0000-0000-000000000007"}}]'::jsonb);
INSERT INTO inspection_records
 (id,inspection_type_id,semester_id,week_id,department_id,student_id,student_no_snapshot,student_name_snapshot,
  class_id,class_name_snapshot,grade_snapshot,occurred_at,source,status,submission_id,dedup_key,created_by)
VALUES
 ('c0000000-0000-0000-0000-000000000003','30000000-0000-0000-0000-000000000001','b0000000-0000-0000-0000-000000000002',
  'b0000000-0000-0000-0000-000000000003','10000000-0000-0000-0000-000000000002','{ids['studentA']}','000001','E2E student A',
  '{ids['class']}','E2E class','2026级','{fixture['weekStart']} 08:00+08','MANUAL','CONFIRMED','c0000000-0000-0000-0000-000000000001',repeat('d',64),'{actor}'),
 ('c0000000-0000-0000-0000-000000000009','30000000-0000-0000-0000-000000000001','b0000000-0000-0000-0000-000000000002',
  'b0000000-0000-0000-0000-000000000003','10000000-0000-0000-0000-000000000002','{ids['studentB']}','000002','E2E student B',
  '{ids['class']}','E2E class','2026级','{fixture['weekStart']} 09:00+08','MANUAL','CONFIRMED','c0000000-0000-0000-0000-000000000001',repeat('e',64),'{actor}'),
 ('c0000000-0000-0000-0000-000000000006','30000000-0000-0000-0000-000000000001','b0000000-0000-0000-0000-000000000002',
  'b0000000-0000-0000-0000-000000000003',NULL,'{ids['studentA']}','000001','E2E student A',
  '{ids['class']}','E2E class','2026级','{fixture['weekStart']} 10:00+08','MANUAL','CONFIRMED','c0000000-0000-0000-0000-000000000004',repeat('f',64),'{actor}'),
 ('c0000000-0000-0000-0000-000000000007','30000000-0000-0000-0000-000000000001','b0000000-0000-0000-0000-000000000002',
  'b0000000-0000-0000-0000-000000000003',NULL,'{ids['studentB']}','000002','E2E student B',
  '{ids['class']}','E2E class','2026级','{fixture['weekStart']} 11:00+08','MANUAL','CONFIRMED','c0000000-0000-0000-0000-000000000004',repeat('1',64),'{actor}');
INSERT INTO attendance_details(record_id,course_id,absence_hours,period_text,classroom_id,penalty_multiplier)
VALUES
 ('c0000000-0000-0000-0000-000000000003','{ids['course']}',1,'1','{ids['room']}',1),
 ('c0000000-0000-0000-0000-000000000009','{ids['course']}',1,'2','{ids['room']}',1),
 ('c0000000-0000-0000-0000-000000000006','{ids['course']}',1,'3','{ids['room']}',1),
 ('c0000000-0000-0000-0000-000000000007','{ids['course']}',1,'4','{ids['room']}',1);
""".encode())
            if extra_record_ids:
                ids_sql = ','.join(f"'{value}'::uuid" for value in extra_record_ids)
                run(sql_command('-v', 'ON_ERROR_STOP=1'), input=f"""
INSERT INTO inspection_records(id,inspection_type_id,semester_id,week_id,department_id,student_id,student_no_snapshot,student_name_snapshot,
 class_id,class_name_snapshot,grade_snapshot,occurred_at,source,status,submission_id,dedup_key,created_by)
SELECT extra.id,r.inspection_type_id,r.semester_id,r.week_id,r.department_id,r.student_id,r.student_no_snapshot,r.student_name_snapshot,
 r.class_id,r.class_name_snapshot,r.grade_snapshot,r.occurred_at + extra.ordinality * interval '1 minute',r.source,r.status,r.submission_id,
 replace(extra.id::text,'-','') || repeat('0',32),r.created_by
FROM inspection_records r CROSS JOIN unnest(ARRAY[{ids_sql}]) WITH ORDINALITY extra(id,ordinality)
WHERE r.id='c0000000-0000-0000-0000-000000000003';
INSERT INTO attendance_details(record_id,course_id,absence_hours,period_text,classroom_id,penalty_multiplier)
SELECT id,'{ids['course']}',1,'1','{ids['room']}',1 FROM unnest(ARRAY[{ids_sql}]) AS id;
""".encode())
            report_record_id = 'c0000000-0000-0000-0000-000000000010'
            run(sql_command('-v', 'ON_ERROR_STOP=1'), input=f"""
INSERT INTO inspection_records(id,inspection_type_id,semester_id,week_id,department_id,occurred_at,source,dedup_key,created_by,remark)
VALUES ('{report_record_id}','30000000-0000-0000-0000-000000000001','b0000000-0000-0000-0000-000000000002',
 'b0000000-0000-0000-0000-000000000003','10000000-0000-0000-0000-000000000002','{fixture['weekStart']} 08:00+08',
 'MANUAL',repeat('c',64),'{actor}','weekly report submission-to-summary browser fixture');
INSERT INTO attendance_details(record_id,course_id,absence_hours,period_text,classroom_id,penalty_multiplier)
VALUES ('{report_record_id}','{ids['course']}',1,'1','{ids['room']}',1);
""".encode())
            fixture['reportingSubmissionRecordId'] = report_record_id
            reporting_role_users = {
                'minister': ('reporting-browser-office-minister', str(uuid.uuid4())),
                'viceMinister': ('reporting-browser-office-vice', str(uuid.uuid4())),
                'presidium': ('reporting-browser-presidium', str(uuid.uuid4())),
                'scopedAdmin': ('reporting-browser-scoped-admin', str(uuid.uuid4())),
                'member': ('reporting-browser-member', str(uuid.uuid4())),
                'officeMember': ('reporting-browser-office-member', str(uuid.uuid4())),
                'studyPresidium': ('reporting-browser-study-presidium', str(uuid.uuid4())),
            }
            role_user_values = ',\n'.join(
                f"('{user_id}'::uuid,'{login_name}','{display_name}',{department_id})"
                for user_id, login_name, display_name, department_id in [
                    (reporting_role_users['minister'][1], reporting_role_users['minister'][0], '浏览器办公室部长', "'10000000-0000-0000-0000-000000000001'::uuid"),
                    (reporting_role_users['viceMinister'][1], reporting_role_users['viceMinister'][0], '浏览器办公室副部长', "'10000000-0000-0000-0000-000000000001'::uuid"),
                    (reporting_role_users['presidium'][1], reporting_role_users['presidium'][0], '浏览器主席团成员', "'10000000-0000-0000-0000-000000000001'::uuid"),
                    (reporting_role_users['scopedAdmin'][1], reporting_role_users['scopedAdmin'][0], '浏览器指定通报管理员', 'NULL::uuid'),
                    (reporting_role_users['member'][1], reporting_role_users['member'][0], '浏览器普通成员', 'NULL::uuid'),
                    (reporting_role_users['officeMember'][1], reporting_role_users['officeMember'][0], '浏览器办公室委员', "'10000000-0000-0000-0000-000000000001'::uuid"),
                    (reporting_role_users['studyPresidium'][1], reporting_role_users['studyPresidium'][0], '浏览器学习部主席团', "'10000000-0000-0000-0000-000000000002'::uuid"),
                ]
            )
            role_user_ids = reporting_role_users
            role_sql = f"""
INSERT INTO accounts(id,login_name,name,password_hash,status,account_kind,system_role,is_super_admin,must_change_password,primary_department_id)
SELECT fixture.account_id,fixture.login_name,fixture.display_name,source.password_hash,'ACTIVE','SYSTEM','MEMBER',false,false,fixture.department_id
FROM accounts source
CROSS JOIN (VALUES {role_user_values}) AS fixture(account_id,login_name,display_name,department_id)
WHERE source.login_name='browser-admin';
INSERT INTO user_org_roles(id,account_id,department_id,organization_role_id)
VALUES
 ('{uuid.uuid4()}','{role_user_ids['minister'][1]}','10000000-0000-0000-0000-000000000001','20000000-0000-0000-0000-000000000002'),
 ('{uuid.uuid4()}','{role_user_ids['viceMinister'][1]}','10000000-0000-0000-0000-000000000001','20000000-0000-0000-0000-000000000003'),
 ('{uuid.uuid4()}','{role_user_ids['presidium'][1]}','10000000-0000-0000-0000-000000000001','20000000-0000-0000-0000-000000000001'),
 ('{uuid.uuid4()}','{role_user_ids['officeMember'][1]}','10000000-0000-0000-0000-000000000001','20000000-0000-0000-0000-000000000004'),
 ('{uuid.uuid4()}','{role_user_ids['studyPresidium'][1]}','10000000-0000-0000-0000-000000000002','20000000-0000-0000-0000-000000000001');
""".encode()
            run(sql_command('-v', 'ON_ERROR_STOP=1'), input=role_sql)
            if os.environ.get('BROWSER_SUITE') == 'weekly-report-permissions':
                run(sql_command('-v', 'ON_ERROR_STOP=1'), input=f"UPDATE accounts SET system_role='ADMIN' WHERE id='{role_user_ids['scopedAdmin'][1]}';".encode())
            fixture['reportingRoleUsers'] = {name: login_name for name, (login_name, _) in reporting_role_users.items()}
            fixture['authPassword'] = changed_password
            # The calendar regression above intentionally changes week A's
            # number to 3; restore this report fixture's current week to 1.
            run(sql_command('-v', 'ON_ERROR_STOP=1'), input=b"UPDATE semester_weeks SET week_no=1 WHERE id='b0000000-0000-0000-0000-000000000003';")
            if os.environ.get('BROWSER_SUITE') == 'weekly-report-permissions':
                browser_suite('weekly-report-permissions')
                report['status'] = 'passed'
                raise SystemExit(0)
            if os.environ.get('BROWSER_SUITE') == 'weekly-report-batch-correction':
                browser_suite('weekly-report-batch-correction')
                report['status'] = 'passed'
                raise SystemExit(0)
            browser_suite('weekly-report-summary')
            if os.environ.get('BROWSER_SUITE') == 'weekly-report-summary':
                browser_suite('weekly-report-roles')
            browser_suite('weekly-report-correction')
            report['status'] = 'passed'
            raise SystemExit(0)

        if os.environ.get('BROWSER_SUITE') == 'dictionary':
            fixture['dictionaryOnly'] = True
            browser_suite('platform-regression')
            report['status'] = 'passed'
            raise SystemExit(0)

        if os.environ.get('BROWSER_SUITE') == 'sidebar':
            fixture['sidebarOnly'] = True
            browser_suite('platform-regression')
            report['status'] = 'passed'
            raise SystemExit(0)

        if os.environ.get('BROWSER_SUITE') == 'device-session-limit':
            fixture['authPassword'] = changed_password
            browser_suite('device-session-limit')
            report['status'] = 'passed'
            raise SystemExit(0)

        if os.environ.get('BROWSER_SUITE') == 'session-renewal':
            # Only the disposable signing key and synthetic account are used here.
            # Force real JWT expiry without waiting 15 minutes or weakening the running API.
            actor = run(sql_command('-tAc', "SELECT id || '|' || session_version FROM accounts WHERE login_name='browser-admin'"), text=True).stdout.strip().split('|')
            def jwt_part(value):
                return base64.urlsafe_b64encode(json.dumps(value).encode()).rstrip(b'=').decode()
            unsigned = jwt_part({'alg': 'HS256', 'typ': 'JWT'}) + '.' + jwt_part({'sub': actor[0], 'ver': int(actor[1]), 'iss': 'four-check-management-system', 'iat': int(time.time()) - 1000, 'exp': int(time.time()) - 60})
            expired = unsigned + '.' + base64.urlsafe_b64encode(hmac.new(ENV['JWT_SECRET'].encode(), unsigned.encode(), hashlib.sha256).digest()).rstrip(b'=').decode()
            PRIVATE_VALUES.append(expired)
            fixture.update(expiredAccessToken=expired, authPassword=changed_password)
            browser_suite('session-renewal')
            report['status'] = 'passed'
            raise SystemExit(0)

        if os.environ.get('BROWSER_SUITE') in ('account-write-conflict', 'admin-read-contract'):
            browser_suite(os.environ['BROWSER_SUITE'])
            report['status'] = 'passed'
            raise SystemExit(0)

        if os.environ.get('BROWSER_SUITE') == 'auth-errors':
            fixture.update(authPassword=changed_password, nextPassword=secrets.token_hex(20))
            PRIVATE_VALUES.append(fixture['nextPassword'])
            run(sql_command('-v', 'ON_ERROR_STOP=1', '-c', "CREATE FUNCTION reject_auth_session_mutation() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'isolated auth persistence failure'; END $$; CREATE TRIGGER reject_auth_session_mutation BEFORE INSERT OR UPDATE ON refresh_sessions FOR EACH ROW EXECUTE FUNCTION reject_auth_session_mutation()"))
            try:
                browser_suite('auth-errors-failure')
            finally:
                run(sql_command('-v', 'ON_ERROR_STOP=1', '-c', 'DROP TRIGGER reject_auth_session_mutation ON refresh_sessions; DROP FUNCTION reject_auth_session_mutation()'))
            browser_suite('auth-errors-retry')
            report['status'] = 'passed'
            raise SystemExit(0)

        if os.environ.get('BROWSER_SUITE') == 'auth-refresh-atomic':
            run(sql_command('-v', 'ON_ERROR_STOP=1', '-c', "CREATE FUNCTION reject_refresh_insert() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'isolated refresh save failure'; END $$; CREATE TRIGGER reject_refresh_insert BEFORE INSERT ON refresh_sessions FOR EACH ROW EXECUTE FUNCTION reject_refresh_insert()"))
            try:
                browser_suite('auth-refresh-failure')
            finally:
                run(sql_command('-v', 'ON_ERROR_STOP=1', '-c', 'DROP TRIGGER reject_refresh_insert ON refresh_sessions; DROP FUNCTION reject_refresh_insert()'))
            browser_suite('auth-refresh-retry')
            report['status'] = 'passed'
            raise SystemExit(0)

        if os.environ.get('BROWSER_SUITE') in ('unattended-classroom', 'late-return', 'morning-attendance', 'dormitory-hygiene', 'hygiene-areas', 'public-dormitory-hygiene', 'classroom-hygiene', 'attendance-filter-scope'):
            fixture.update(authPassword=changed_password, matrixPassword=secrets.token_hex(20))
            PRIVATE_VALUES.append(fixture['matrixPassword'])
            browser_suite(os.environ['BROWSER_SUITE'])
            if os.environ['BROWSER_SUITE'] == 'hygiene-areas':
                audit_counts = run(sql_command('-tAc', "SELECT count(*),count(*) FILTER (WHERE actor_id IS NOT NULL AND request_id <> '' AND after_json IS NOT NULL),count(*) FILTER (WHERE before_json IS NOT NULL AND before_json <> 'null'::jsonb) FROM audit_logs WHERE action='MASTER_DATA_CHANGED' AND after_json->>'kind' IN ('classroom-hygiene-areas','public-dormitory-hygiene-areas')"), text=True).stdout.strip()
                if audit_counts != '10|10|4':
                    raise RuntimeError('Area audit transaction coverage mismatch: ' + audit_counts)
                report['cases'].append('真实 PostgreSQL 区域十条审计包含操作者、请求标识、后值，四次修改保留前值')
            report['status'] = 'passed'
            raise SystemExit(0)

        report['status'] = 'failed'
        browser_suite('template-missing')
        actor = run(sql_command('-tAc', "SELECT id FROM accounts WHERE login_name='browser-admin'"), text=True).stdout.strip()
        run(['go', 'build', '-o', str(temp / 'publisher'), './cmd/publish-attendance-template'], cwd=ROOT / 'server')
        template_path = temp / 'template.xlsx'
        template_type = {'unattended-import': 'UNATTENDED_CLASSROOM', 'morning-import': 'MORNING_ATTENDANCE', 'late-return-import': 'LATE_RETURN', 'dormitory-hygiene-import': 'DORMITORY_HYGIENE', 'classroom-hygiene-import': 'CLASSROOM_HYGIENE', 'import-scoped-targets': 'DORMITORY_HYGIENE'}.get(os.environ.get('BROWSER_SUITE'), 'ATTENDANCE_RATE')
        publication = json.loads(run([str(temp / 'publisher'), '--type-code', template_type, '--apply', '--actor-id', actor, '--reason', 'isolated browser regression', '--output', str(template_path)], text=True).stdout)
        fixture['templateSHA'] = publication['sha256']
        if template_type != 'ATTENDANCE_RATE':
            wrong_template = OUTPUT / 'attendance-template.xlsx'
            run([str(temp / 'publisher'), '--output', str(wrong_template)])
            fixture['wrongTemplateFile'] = str(wrong_template)
        namespace = 'http://schemas.openxmlformats.org/spreadsheetml/2006/main'
        ET.register_namespace('', namespace)
        for kind in ('valid', 'invalid', 'corrected'):
            destination = OUTPUT / (kind + '.xlsx')
            with zipfile.ZipFile(template_path) as source, zipfile.ZipFile(destination, 'w', zipfile.ZIP_DEFLATED) as target:
                for item in source.infolist():
                    data = source.read(item.filename)
                    if item.filename == 'xl/worksheets/sheet1.xml':
                        sheet = ET.fromstring(data)
                        rows = sheet.find('{'+namespace+'}sheetData')
                        for row in list(rows):
                            if int(row.attrib['r']) >= 5: rows.remove(row)
                        for index in range(2):
                            values = [f'00000{index+1}', f'E2E student {"A" if index == 0 else "B"}', 'E2E class', 'E2E course', fixture['date'], '08:00', '1-2', '2', 'E2E building 101', 'E2E import']
                            if kind != 'valid': values[5] = '10:00'
                            if template_type == 'ATTENDANCE_RATE': values = values[:3] + [fixture['date'], 'E2E course', '1-2' if kind == 'valid' else '3-4', '2', 'E2E building 101', 'E2E import']
                            if template_type == 'MORNING_ATTENDANCE': values = values[:3] + [fixture['date'], 'E2E import']
                            if template_type == 'LATE_RETURN': values = values[:3] + [fixture['date'], '23:05:00', f'E2E dorm area E2E dorm building {101+index}', 'E2E import']
                            if template_type == 'DORMITORY_HYGIENE': values = [f'E2E dorm area E2E dorm building {101+index}', fixture['date'], '', '首轮', '优秀' if index == 0 else '不合格', 'E2E class', '' if index == 0 else '000001', '' if index == 0 else '地面', '对象检查', 'E2E import']
                            if template_type == 'CLASSROOM_HYGIENE': values = [f'E2E building {101+index}', '前排', fixture['date'], '', '首轮', '优秀' if index == 0 else '不合格', 'E2E class', '' if index == 0 else '000001', '' if index == 0 else '地面', '区域检查', 'E2E import']
                            if kind == 'invalid' and index == 1: values[0] = 'UNKNOWN'
                            row = ET.SubElement(rows, '{'+namespace+'}row', {'r':str(index+5)})
                            for col, value in enumerate(values):
                                cell = ET.SubElement(row, '{'+namespace+'}c', {'r':chr(65+col)+str(index+5), 't':'inlineStr'})
                                ET.SubElement(ET.SubElement(cell, '{'+namespace+'}is'), '{'+namespace+'}t').text = value
                        data = ET.tostring(sheet, encoding='utf-8', xml_declaration=True)
                    target.writestr(item, data)
            fixture[kind+'File'] = str(destination)
        (OUTPUT / 'bad.txt').write_text('invalid')
        fixture['badFile'] = str(OUTPUT / 'bad.txt')
        if os.environ.get('BROWSER_SUITE') == 'import-source-compensation':
            run(sql_command('-v', 'ON_ERROR_STOP=1', '-c', "CREATE FUNCTION reject_import_batch() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'isolated batch failure'; END $$; CREATE TRIGGER reject_import_batch BEFORE INSERT ON import_batches FOR EACH ROW EXECUTE FUNCTION reject_import_batch()"))
            try:
                browser_suite('import-source-failure')
            finally:
                run(sql_command('-v', 'ON_ERROR_STOP=1', '-c', "DROP TRIGGER reject_import_batch ON import_batches; DROP FUNCTION reject_import_batch()"))
            counts = run(sql_command('-tAc', "SELECT (SELECT count(*) FROM files WHERE retention_type='IMPORT_SOURCE' AND status='FAILED' AND failure_code='ORPHANED_IMPORT_SOURCE'),(SELECT count(*) FROM import_batches),(SELECT count(*) FROM audit_logs WHERE action='FILE_UPLOAD_FAILED')"), text=True).stdout.strip()
            if counts != '1|0|1': raise RuntimeError('Source compensation persistence mismatch: '+counts)
            object_key = run(sql_command('-tAc', "SELECT object_key FROM files WHERE retention_type='IMPORT_SOURCE' AND status='FAILED'"), text=True).stdout.strip()
            stat = subprocess.run(mc + ['stat', '--json', 'fixture/four-check-files/'+object_key], env=ENV, capture_output=True, text=True)
            stat_output = stat.stdout + stat.stderr
            stat_codes = []
            def collect_codes(value):
                if isinstance(value, dict):
                    for key, nested in value.items():
                        if key.lower() == 'code' and isinstance(nested, str): stat_codes.append(nested)
                        if key == 'message' and nested == 'Object does not exist': stat_codes.append('ObjectDoesNotExist')
                        collect_codes(nested)
                elif isinstance(value, list):
                    for nested in value: collect_codes(nested)
            for line in stat_output.splitlines():
                try: collect_codes(json.loads(line))
                except json.JSONDecodeError: pass
            if stat.returncode == 0 or not any(code in ('NoSuchKey', 'NoSuchObject', 'ObjectDoesNotExist') for code in stat_codes):
                raise RuntimeError('Compensated source absence not proven; structured codes: '+','.join(stat_codes))
            browser_suite('import-source-retry')
            counts = run(sql_command('-tAc', "SELECT count(*) FROM import_batches b JOIN files f ON f.id=b.original_file_id WHERE b.status='PREVIEW_READY' AND f.status='AVAILABLE'"), text=True).stdout.strip()
            if counts != '1': raise RuntimeError('Retry source binding mismatch')
            report['cases'].append('实际数据库补偿状态和审计、MinIO对象缺失、重试新源文件关联均已核对')
            report['status'] = 'passed'
            raise SystemExit(0)
        if os.environ.get('BROWSER_SUITE') == 'import-scoped-targets':
            fixture['authPassword'] = changed_password
            attendance_template = temp / 'attendance-published.xlsx'
            run([str(temp / 'publisher'), '--apply', '--actor-id', actor, '--reason', 'isolated attendance scope recovery', '--output', str(attendance_template)])
            attendance_invalid = OUTPUT / 'attendance-invalid.xlsx'
            with zipfile.ZipFile(attendance_template) as source, zipfile.ZipFile(attendance_invalid, 'w', zipfile.ZIP_DEFLATED) as target:
                for item in source.infolist():
                    data = source.read(item.filename)
                    if item.filename == 'xl/worksheets/sheet1.xml':
                        sheet = ET.fromstring(data)
                        rows = sheet.find('{'+namespace+'}sheetData')
                        for row in list(rows):
                            if int(row.attrib['r']) >= 5: rows.remove(row)
                        row = ET.SubElement(rows, '{'+namespace+'}row', {'r': '5'})
                        values = ['UNKNOWN', 'E2E student A', 'E2E class', 'E2E course', fixture['date'], '08:00', '1-2', '2', 'E2E building 101', 'E2E invalid recovery']
                        for col, value in enumerate(values):
                            cell = ET.SubElement(row, '{'+namespace+'}c', {'r':chr(65+col)+'5', 't':'inlineStr'})
                            ET.SubElement(ET.SubElement(cell, '{'+namespace+'}is'), '{'+namespace+'}t').text = value
                        data = ET.tostring(sheet, encoding='utf-8', xml_declaration=True)
                    target.writestr(item, data)
            fixture['attendanceInvalidFile'] = str(attendance_invalid)
            browser_suite('import-scoped-targets')
            report['status'] = 'passed'
            raise SystemExit(0)
        if os.environ.get('BROWSER_SUITE') in ('import-rollback', 'unattended-import', 'morning-import', 'late-return-import', 'dormitory-hygiene-import', 'classroom-hygiene-import'):
            fixture['authPassword'] = changed_password
            browser_suite(os.environ['BROWSER_SUITE'])
            counts = run(sql_command('-tAc', "SELECT count(*),count(*) FILTER (WHERE rolled_back_at IS NOT NULL) FROM import_batches WHERE status='ROLLED_BACK'"), text=True).stdout.strip()
            if counts != '1|1':
                raise RuntimeError('Rollback batch persistence mismatch: ' + counts)
            if os.environ['BROWSER_SUITE'] in ('unattended-import', 'morning-import', 'late-return-import', 'dormitory-hygiene-import', 'classroom-hygiene-import'):
                type_counts = run(sql_command('-tAc', f"SELECT (SELECT count(*) FROM inspection_records r JOIN inspection_types t ON t.id=r.inspection_type_id WHERE t.code='ATTENDANCE_RATE'),(SELECT count(*) FROM inspection_records r JOIN inspection_types t ON t.id=r.inspection_type_id WHERE t.code='{template_type}' AND r.deleted_at IS NULL),(SELECT count(*) FROM inspection_records r JOIN inspection_types t ON t.id=r.inspection_type_id WHERE t.code='{template_type}' AND r.deleted_at IS NOT NULL AND r.import_batch_id IS NOT NULL),(SELECT count(*) FROM import_batches WHERE status='PARSE_FAILED')"), text=True).stdout.strip()
                if type_counts != '0|2|2|1':
                    raise RuntimeError('Course import type/rollback persistence mismatch: ' + type_counts)
                report['cases'].append('真实数据库无到课率串入；目标类型两条有效记录、两条回滚留痕及一个错误模板批次保留')
            report['status'] = 'passed'
            raise SystemExit(0)
        if os.environ.get('BROWSER_SUITE') == 'attendance-regression':
            fixture['authPassword'] = changed_password
            browser_suite('attendance-regression')
            report['status'] = 'passed'
            raise SystemExit(0)
        fixture['authPassword'] = changed_password
        browser_suite('attendance-regression')
        recovery = browser_suite('import-recovery')
        # IDs came from the real browser responses; validate before SQL interpolation.
        invalid_id = str(uuid.UUID(recovery['invalidBatchId']))
        corrected_id = str(uuid.UUID(recovery['correctedBatchId']))
        verification_sql = f"SELECT (SELECT count(*) FROM import_batches WHERE id='{invalid_id}' AND status='PREVIEW_READY' AND invalid_rows=1),(SELECT count(*) FROM inspection_records WHERE import_batch_id='{invalid_id}'),(SELECT count(*) FROM inspection_records WHERE import_batch_id='{corrected_id}'),(SELECT count(*) FROM audit_logs WHERE resource_id='{corrected_id}' AND action='IMPORT_BATCH_CONFIRMED')"
        counts = run(sql_command('-tAc', verification_sql), text=True).stdout.strip()
        if counts != '1|0|2|1': raise RuntimeError('Recovery persistence/audit invariant failed: ' + counts)
        report['recoveryDatabaseCheck'] = 'Original error batch retained with zero records; corrected batch has two records and one confirmation audit'
        fixture.update(permissionBatchId=invalid_id, authPassword=changed_password, matrixPassword=secrets.token_hex(20))
        PRIVATE_VALUES.append(fixture['matrixPassword'])
        browser_suite('import-permission-matrix')
        browser_suite('unattended-classroom')
        browser_suite('late-return')
        browser_suite('morning-attendance')
        browser_suite('dormitory-hygiene')
        fixture.pop('authPassword')
        fixture.pop('matrixPassword')
        browser_suite('platform-regression')
        fixture['memberPassword'] = secrets.token_hex(20)
        PRIVATE_VALUES.append(fixture['memberPassword'])
        browser_suite('account-regression')
        # Pause only our disposable process: inject a real storage timeout while
        # leaving API/PostgreSQL running. Always resume before normal cleanup.
        minio_process.send_signal(signal.SIGSTOP)
        try:
            try:
                OPENER.open(f'http://127.0.0.1:{api_port}/health/ready', timeout=10)
                raise RuntimeError('Readiness stayed healthy during storage outage')
            except urllib.error.HTTPError as error:
                if error.code != 503: raise
            browser_suite('object-storage-failure')
        finally:
            minio_process.send_signal(signal.SIGCONT)
        wait_url(f'http://127.0.0.1:{api_port}/health/ready')
        browser_suite('object-storage-recovery')
        downloaded = OUTPUT / 'downloaded-template.xlsx'
        if hashlib.sha256(downloaded.read_bytes()).hexdigest() != fixture['templateSHA']:
            raise RuntimeError('Downloaded template differs from published bytes')
        report['status'] = 'passed'

    except Exception as error:
        report['status'] = 'failed'
        # Never serialize subprocess arguments: mc/login invocations contain secrets.
        report['failureType'] = type(error).__name__
        if not isinstance(error, subprocess.CalledProcessError):
            report['failure'] = sanitize(str(error))
        api_log = service_logs.get('api')
        if os.environ.get('BROWSER_SUITE') == 'weekly-report-summary' and api_log and api_log.exists():
            (OUTPUT / 'api-diagnostics.log').write_text(sanitize(api_log.read_text(errors='replace')))
        if session_open and report['cases']:
            try:
                cli('screenshot')
                (OUTPUT / 'failure-snapshot.txt').write_text(sanitize(cli('snapshot')))
            except Exception:
                pass
        raise RuntimeError('Browser regression failed; see sanitized summary.json') from None
    finally:
        cleanup_errors = []
        if session_open:
            try:
                cli('close')
            except Exception:
                cleanup_errors.append('browser session close failed')
        for process in reversed(processes):
            process.terminate()
            try:
                process.wait(timeout=10)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait()
        if container_created:
            cleanup = subprocess.run(['docker', 'rm', '-f', container], capture_output=True)
            if cleanup.returncode: cleanup_errors.append('disposable database cleanup failed')
        report['cleanupErrors'] = cleanup_errors
        report['consoleCoverage'] = 'calendar suite; other suites assert observable UI/API behavior and uncaught errors where reported'
        if cleanup_errors: report['status'] = 'failed'
        (OUTPUT / 'summary.json').write_text(json.dumps(report, ensure_ascii=False, indent=2))
        print('Browser report:', OUTPUT, flush=True)
        if cleanup_errors: raise RuntimeError('Disposable resource cleanup failed; see summary.json')
