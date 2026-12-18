#!/usr/bin/env python3
"""Verify student document publication using isolated services and fictional records.

Run from the repository root with:
    python3 server/scripts/verify-student-documents.py

Requires PostgreSQL 16 client and server binaries, Go, MinIO, mc, LibreOffice
(soffice) and Poppler (pdftoppm) on PATH. Services listen on random loopback
ports and are removed on exit. The script uses only generated credentials.
"""
import contextlib
import copy
import http.cookiejar
import io
import json
import os
import pathlib
import secrets
import shutil
import socket
import struct
import subprocess
import tempfile
import time
import urllib.error
import urllib.request
import uuid
import zipfile
from urllib.parse import quote

REPO = pathlib.Path(__file__).resolve().parents[1]
OPENER = urllib.request.build_opener(urllib.request.ProxyHandler({}))

student_names = ('虚构同名', '虚构同名', '虚构未编号', '虚构待确认', '虚构历史', '虚构无模板')
student_numbers = tuple(f'S-QA53-PRIVATE-000{i}' for i in range(1, 7))
student_ids = tuple(str(uuid.uuid4()) for _ in student_names)
case_ids = tuple(str(uuid.uuid4()) for _ in student_names)
sample = {
    'schemaVersion': 2,
    'content': [
        {'type': 'paragraph', 'attrs': {'letterhead': True}, 'content': [{'type': 'text', 'text': '合成院学红头'}]},
        {'type': 'paragraph', 'content': [{'type': 'templateField', 'attrs': {'key': 'discipline.issueNumber'}}]},
        {'type': 'paragraph', 'content': [
            {'type': 'text', 'text': '姓名 '},
            {'type': 'templateField', 'attrs': {'key': 'discipline.studentName'}},
            {'type': 'text', 'text': ' 学号 '},
            {'type': 'templateField', 'attrs': {'key': 'discipline.studentNumber'}},
            {'type': 'text', 'text': ' 班级 '},
            {'type': 'templateField', 'attrs': {'key': 'discipline.class'}}]},
        {'type': 'paragraph', 'content': [
            {'type': 'text', 'text': '条款 '},
            {'type': 'templateField', 'attrs': {'key': 'discipline.clauseReference'}},
            {'type': 'text', 'text': ' 凭据-隐藏 SYNTHETIC-INTERNAL-FIELD '}]},
    ],
}

def assert_eq(actual, expected, label):
    if actual != expected:
        raise AssertionError(f'{label}: expected {expected!r}, got {actual!r}')

class Actor:
    def __init__(self):
        self.token = None
        self.cookies = http.cookiejar.CookieJar()
        self.requester = urllib.request.build_opener(urllib.request.ProxyHandler({}),
                                                     urllib.request.HTTPCookieProcessor(self.cookies))

    def call(self, method, path, status, data=None, headers=None):
        request_headers = {'Origin': os.environ['VERIFY_STUDENT_DOCS_API']}
        if data is not None:
            request_headers['Content-Type'] = 'application/json'
            data = json.dumps(data, ensure_ascii=False).encode()
        if self.token:
            request_headers['Authorization'] = f'Bearer {self.token}'
        request_headers.update(headers or {})
        request = urllib.request.Request(os.environ["VERIFY_STUDENT_DOCS_API"] + path, data=data, method=method, headers=request_headers)
        try:
            response = self.requester.open(request, timeout=45)
        except urllib.error.HTTPError as err:
            response = err
        with response:
            body = response.read()
            actual = response.code
            response_type = response.headers.get_content_type()
            parsed = json.loads(body) if response_type == 'application/json' and body else None
            label = f'{method} {path}. Error code {parsed.get("code") if isinstance(parsed, dict) else None}'
            assert_eq(actual, status, label)
            return parsed, body, response.headers

    def log_in_admin(self, name, password):
        payload, _, _ = self.call('POST', '/api/v1/auth/login', 200,
                                   {'loginName': name, 'password': password})
        self.token = payload['accessToken']

    def log_in_student(self, index):
        password = secrets.token_hex(12)
        identity = {'studentNo': student_numbers[index], 'password': password}
        self.call('POST', '/api/v1/student/auth/activate', 204,
                  {**identity, 'confirmPassword': password, 'name': student_names[index]})
        payload, _, _ = self.call('POST', '/api/v1/student/auth/login', 200, identity)
        assert_eq(payload['mustChangePassword'], False, 'synthetic student can use business endpoints')
        self.token = payload['accessToken']

def sql(statement):
    return subprocess.run(['psql', '-X', '-q', '-v', 'ON_ERROR_STOP=1', '-At'], input=statement,
                          encoding='utf-8', stdout=subprocess.PIPE, check=True).stdout.strip()

def literal(value):
    return "'" + str(value).replace("'", "''") + "'"

def object_command(*parameters):
    return subprocess.run(['mc','--config-dir',os.environ['QA_MC_CONFIG'], *parameters], check=True,
                          stdout=subprocess.PIPE, stderr=subprocess.PIPE)

def seed():
    sql((REPO / 'internal/store/testdata/phase_two_extension_seed.sql').read_text())
    actor_id = sql("UPDATE accounts SET must_change_password=false WHERE login_name='qa-main' RETURNING id")
    sem = 'a0000000-0000-0000-0000-000000000003'
    wk = 'a0000000-0000-0000-0000-000000000004'
    grade = 'a0000000-0000-0000-0000-000000000005'
    klass = 'a0000000-0000-0000-0000-000000000006'
    report = str(uuid.uuid4())
    version = str(uuid.uuid4())
    rule = str(uuid.uuid4())
    legacy_rule = str(uuid.uuid4())
    sql(f"""
BEGIN;
INSERT INTO weekly_reports(id,semester_id,week_id,created_by,updated_by) VALUES('{report}','{sem}','{wk}','{actor_id}','{actor_id}');
INSERT INTO weekly_report_versions(id,report_id,version_no,content_json,source_fingerprint,created_by) VALUES('{version}','{report}',1,'{{}}',repeat('0',64),'{actor_id}');
INSERT INTO discipline_rule_versions(id,version,status,created_by,published_by,published_at,legacy_basis_retired)
VALUES ('{rule}',1,'PUBLISHED','{actor_id}','{actor_id}',now(),false),
       ('{legacy_rule}',2,'SUPERSEDED','{actor_id}','{actor_id}',now(),true);
INSERT INTO discipline_rule_current(version_id) VALUES('{rule}');
INSERT INTO discipline_rule_groups(version_id,group_key,name,sort_order)
VALUES('{rule}','qa-main','虚构累计',1),('{rule}','qa-no-template','没有模板',2),('{legacy_rule}','qa-main','历史累计',1);
INSERT INTO discipline_rule_tiers(group_id,code,name,lower_bound,sort_order,teacher_confirmation_required,authority_number,clause_reference)
SELECT id,'FIRST','合成警告',3,1,false,'依据虚构文号','虚构条款' FROM discipline_rule_groups;
COMMIT;
""")
    for i, (student_id, case_id) in enumerate(zip(student_ids, case_ids)):
        status = 'PENDING' if i == 3 else 'APPROVED'
        evidence = {'student': {'name': student_names[i], 'class': '虚构快照班', 'grade': '2026',
                                'classNumber': '1', 'id': student_id, 'studentId': student_id},
                    'tier': {'authority_number': '合成依据', 'clause_reference': '虚构条款', 'name': '合成警告'},
                    'sources': []}
        group = 'qa-no-template' if i == 5 else 'qa-main'
        case_rule = legacy_rule if i == 4 else rule
        sql(f"""
INSERT INTO students(id,student_no,name,grade_id,class_id)
VALUES('{student_id}',{literal(student_numbers[i])},{literal(student_names[i])},'{grade}','{klass}');
INSERT INTO discipline_cases(id,semester_id,student_number,group_key,tier_code,report_version_id,rule_version_id,accumulated_amount,evidence,status,decision_source,decided_at,due_at,responsibility_class_id)
VALUES('{case_id}','{sem}',{literal(student_numbers[i])},'{group}','FIRST','{version}','{case_rule}',3,{literal(json.dumps(evidence, ensure_ascii=False))},
   '{status}',CASE WHEN '{status}'='APPROVED' THEN 'RULE' END,
   CASE WHEN '{status}'='APPROVED' THEN '2026-09-08 10:00:00+08'::timestamptz END,
   CASE WHEN '{status}'='PENDING' THEN now()+interval '365 days' END,
   '{klass}');
""")
    return rule

def main():
    rule = seed()
    base = '/api/v1'
    admin = Actor()
    admin.log_in_admin('qa-main', os.environ['BOOTSTRAP_ADMIN_PASSWORD'])
    owner = Actor()
    owner.log_in_student(0)
    peer = Actor()
    peer.log_in_student(1)
    admin.call('PUT', base + '/discipline/document-templates', 200,
               {'ruleId': rule, 'groupKey': 'qa-main', 'tierCode': 'FIRST', 'document': sample})
    admin.call('POST', base + '/discipline/archive/issue-numbers', 200,
               {'caseIds': [case_ids[i] for i in (0, 1, 4, 5)]})
    # Check fixtures and the original DOCX boundary over real HTTP before testing 5.3.
    _, docx, header = admin.call('POST', base + '/discipline/archive/' + case_ids[0] + '/document', 200, {})
    assert_eq(header.get_content_type(), 'application/vnd.openxmlformats-officedocument.wordprocessingml.document', 'staff DOCX MIME')
    with zipfile.ZipFile(io.BytesIO(docx)) as document:
        word = document.read('word/document.xml').decode()
        if student_numbers[0] not in word or '合成院学红头' not in word:
            raise AssertionError('authoritative DOCX did not include expected fixture fields')
    print('Reference DOCX uses expected staff-visible full number and letterhead', flush=True)
    admin.call('POST', base + '/discipline/archive/' + case_ids[2] + '/document', 400, {})
    admin.call('POST', base + '/discipline/archive/' + case_ids[3] + '/document', 404, {})
    owner.call('POST', base + '/discipline/archive/' + case_ids[0] + '/document', 401, {})
    peer.call('POST', base + '/discipline/archive/' + case_ids[0] + '/document', 401, {})
    print('Existing issued/unissued/pending and management-vs-student auth gates verified', flush=True)
    verify_documents(admin, owner, peer)


def verify_documents(admin, owner, peer):
    visitor = Actor()
    disc = '/api/v1/public/disciplines'
    reports = '/api/v1/public/reports'
    personal = '/api/v1/student/disciplines'
    checks = []
    failures = []

    def case(label, action):
        try:
            action()
        except (AssertionError, ValueError, KeyError) as err:
            failures.append(label)
            print(f'FAIL {label}: {err}', flush=True)
        else:
            checks.append(label)
            print(f'PASS {label}', flush=True)

    def error(actor, path, status, code):
        parsed, _, headers = actor.call('GET', path, status)
        assert_eq(parsed['code'], code, path + ' stable code')
        assert_eq(headers.get('Cache-Control'), 'private, no-store', path + ' response cache policy')

    def listing(actor, path, expected, exact=True):
        result, raw, headers = actor.call('GET', path + '?page=1&pageSize=100', 200)
        assert_eq(result['page'], 1, 'page')
        assert_eq(result['pageSize'], 100, 'page size')
        ids = {item['id'] for item in result['items']}
        if exact:
            assert_eq(ids, set(expected), path + ' eligible cases')
            assert_eq(result['total'], len(expected), 'total')
        elif not set(expected).issubset(ids):
            raise AssertionError('expected eligible IDs are missing')
        for forbidden in (*student_numbers, *student_names, '虚构快照班', 'document-previews/', 'objectKey', 'SYNTHETIC-INTERNAL-FIELD'):
            if forbidden.encode() in raw:
                raise AssertionError('list disclosed non-allowlisted field')
        assert_eq(headers.get('Cache-Control'), 'private, no-store', path + ' response cache policy')
        return result

    def manifest(actor, hub, id):
        result, _, headers = actor.call('GET', hub + f'/{id}/preview', 200)
        if not isinstance(result['version'], str) or len(result['version']) < 3 or result['pageCount'] < 1:
            raise AssertionError('invalid preview manifest')
        assert_eq(set(result.keys()), {'pageCount', 'version'}, 'exposure of preview manifest')
        assert_eq(headers.get('Cache-Control'), 'private, no-store', 'manifest no-store')
        return result

    def image(actor, hub, id, version, number=1):
        _, raw, headers = actor.call('GET', hub + f'/{id}/preview/{number}?version={quote(version)}', 200)
        assert_eq(headers.get_content_type(), 'image/png', 'only raster is served')
        assert_eq(headers.get('Cache-Control'), 'private, no-store', 'image no-store')
        assert_eq(raw[:8], b'\x89PNG\r\n\x1a\n', 'PNG data')
        w, h = struct.unpack('>II', raw[16:24])
        assert_eq(max(w, h), 2200, 'raster pixel budget')
        return raw

    snapshots = {}
    owner_id = case_ids[0]
    peer_id = case_ids[1]

    case('anonymous list only approved formally numbered rows', lambda: listing(visitor, disc, [case_ids[i] for i in [0, 1, 4, 5]]))
    case('anonymous cannot open personal listing', lambda: error(visitor, personal, 401, 'STUDENT_AUTH_FAILED'))
    case('management token cannot open personal listing', lambda: error(admin, personal, 401, 'STUDENT_AUTH_FAILED'))
    case('same-name owner exact personal list', lambda: listing(owner, personal, [owner_id]))
    case('same-name peer exact personal list', lambda: listing(peer, personal, [peer_id]))
    case('cross-subject manifest denied', lambda: error(peer, personal + f'/{owner_id}/preview', 404, 'DOCUMENT_NOT_FOUND'))
    case('unissued and pending cannot preview', lambda: [error(visitor, disc + f'/{case_ids[i]}/preview', 404, 'DOCUMENT_NOT_FOUND') for i in (2,3)])
    case('historical retired or missing template retains list entry and reports preview failure', lambda: [error(visitor, disc + f'/{case_ids[i]}/preview', 503, 'PREVIEW_FAILED') for i in (4,5)])
    case('malformed id and invalid page rejected', lambda: [error(visitor, disc + '/invalid/preview', 400, 'INVALID_REQUEST'), error(visitor, disc + '?page=0', 400, 'INVALID_REQUEST')])
    def past_end_pagination():
        result, _, _ = visitor.call('GET', disc + '?page=99&pageSize=100', 200)
        assert_eq(result['items'], [], 'past-end pagination')
        assert_eq(result['total'], 4, 'filtered total remains stable beyond final page')
    case('empty page still reports full filtered total', past_end_pagination)
    audits_before = sql("SELECT count(*) FROM audit_logs WHERE action='DISCIPLINE_DOCUMENT_EXPORTED'")

    def first_preview():
        m = manifest(visitor, disc, owner_id)
        assert_eq(m['pageCount'], 1, 'synthetic document page count')
        png = image(visitor, disc, owner_id, m['version'])
        snapshots.update(discipline=m['version'], png=png)
        assert_eq(manifest(owner, personal, owner_id), m, 'public and personal select same eligible case')
        assert_eq(image(owner, personal, owner_id, m['version']), png, 'same canonical raster')
        error(peer, personal + f'/{owner_id}/preview/1?version=' + m['version'], 404, 'DOCUMENT_NOT_FOUND')
        error(visitor, disc + f'/{owner_id}/preview/2?version=' + m['version'], 409, 'DOCUMENT_CHANGED')
        assert_eq(sql("SELECT count(*) FROM audit_logs WHERE action='DISCIPLINE_DOCUMENT_EXPORTED'"), audits_before, 'preview independent of admin DOCX export')
    case('true discipline conversion and public/owner PNG, cross-subject image denial without fake export audit', first_preview)

    def template_revision():
        old = snapshots['discipline']
        templates, _, _ = admin.call('GET', '/api/v1/discipline/document-templates', 200)
        item = next(it for it in templates['items'] if it['groupKey'] == 'qa-main')
        new_doc = copy.deepcopy(sample)
        new_doc['content'][0]['content'][0]['text'] = 'REVISION B JEWEL 98765'
        new_doc['content'][2]['content'][0]['text'] = 'VERSION TWO VISIBLE NAME '
        admin.call('PUT', '/api/v1/discipline/document-templates', 200,
                   {'ruleId': item['ruleId'], 'groupKey': item['groupKey'], 'tierCode': item['tierCode'], 'revision': item['revision'], 'document': new_doc})
        error(visitor, disc + f'/{owner_id}/preview/1?version=' + old, 409, 'DOCUMENT_CHANGED')
        preview, _, _ = admin.call('POST', f'/api/v1/discipline/archive/{owner_id}/document/preview', 200, {})
        if 'REVISION B JEWEL' not in json.dumps(preview['document'], ensure_ascii=False):
            raise AssertionError('administration preview does not select the updated template')
        current = manifest(visitor, disc, owner_id)
        snapshots['discipline_new'] = current['version']
        new_pages = [image(visitor, disc, owner_id, current['version'], n)
                     for n in range(1, current['pageCount'] + 1)]
        assert_eq(current['version'] == old, False, 'template mutation changes manifest version')
        if current['pageCount'] == 1 and new_pages[0] == snapshots['png']:
            raise AssertionError('manifest changed, but new single raster stayed byte-identical')
    case('template revision invalidates old raster version immediately', template_revision)

    def missing_image():
        version = snapshots['discipline_new']
        key = f"fixture/{os.environ['MINIO_BUCKET']}/document-previews/discipline/{owner_id}/{version}/1.png"
        object_command('rm', key)
        m = manifest(visitor, disc, owner_id)
        image(visitor, disc, owner_id, m['version'])
    case('retry regenerates only the missing object', missing_image)

    def report_publication():
        report_id, previous_id, sem, week = sql("SELECT r.id,v.id,r.semester_id,r.week_id FROM weekly_reports r JOIN weekly_report_versions v ON v.report_id=r.id").split('|')
        listing(visitor, reports, [])
        actor = sql("SELECT id FROM accounts WHERE login_name='qa-main'")
        admin.call('PUT', f'/api/v1/reports/output-settings/week-dates/{sem}/{week}', 200,
                   {'issueDate':'2026-09-08','version':0})
        sql(f"INSERT INTO weekly_report_publications(report_id,report_version_id,published_by) VALUES('{report_id}','{previous_id}','{actor}')")
        listing(visitor, reports, [report_id])
        error(visitor, reports + f'/{report_id}/preview', 503, 'PREVIEW_FAILED')
        admin.call('PUT', '/api/v1/reports/output-settings', 200,
                   {'version': 1, 'wordTypeCodes': ['ATTENDANCE_RATE'], 'excelTypeCodes': ['ATTENDANCE_RATE'],
                    'introduction': '合成封面'})
        old = manifest(visitor, reports, report_id)
        for page in range(1, old['pageCount'] + 1):
            image(visitor, reports, report_id, old['version'], page)
        new_report_version = str(uuid.uuid4())
        sql(f"""INSERT INTO weekly_report_versions(id,report_id,version_no,content_json,source_fingerprint,created_by)
                    VALUES('{new_report_version}','{report_id}',2,'{{"period":{{"semesterName":"虚构版本二","weekNo":1}}}}',repeat('1',64),'{actor}');
                  UPDATE weekly_report_publications SET report_version_id='{new_report_version}' WHERE report_id='{report_id}';""")
        error(visitor, reports + f'/{report_id}/preview/1?version=' + old['version'], 409, 'DOCUMENT_CHANGED')
        new = manifest(visitor, reports, report_id)
        if old['version'] == new['version']:
            raise AssertionError('report version stayed constant across pointer change')
        image(visitor, reports, report_id, new['version'])
        sql(f"DELETE FROM weekly_report_publications WHERE report_id='{report_id}'")
        listing(visitor, reports, [])
        error(visitor, reports + f'/{report_id}/preview/1?version=' + new['version'], 404, 'DOCUMENT_NOT_FOUND')
    case('real weekly raster, empty until publication, replacement rejects old page and withdrawal blocks cached page', report_publication)


    def historical_collective_snapshot():
        record_id = 'a0000000-0000-0000-0000-000000000014'
        submission_id, revision_id = str(uuid.uuid4()), str(uuid.uuid4())
        version_id = sql("SELECT id FROM weekly_report_versions WHERE version_no=1")
        sql(f'''
INSERT INTO department_submissions(id,semester_id,week_id,department_id,inspection_type_id,status,revision_no,row_version,created_by,submitted_by,reviewed_by,request_fingerprint,submitted_at,reviewed_at)
SELECT '{submission_id}',semester_id,week_id,department_id,inspection_type_id,'CONFIRMED',1,2,created_by,created_by,created_by,repeat('e',64),now(),now()
FROM inspection_records WHERE id='{record_id}';
UPDATE inspection_records SET submission_id='{submission_id}',status='CONFIRMED',row_version=2 WHERE id='{record_id}';
INSERT INTO department_submission_revisions(id,submission_id,revision_no,submitted_by,record_ids,records_snapshot)
SELECT '{revision_id}','{submission_id}',1,r.created_by,ARRAY[r.id],jsonb_build_array(jsonb_build_object(
    'record',to_jsonb(r)-'student_id',
    'responsibleStudents',jsonb_build_array(jsonb_build_object('id','{student_ids[0]}','label',{literal(student_names[0])},'studentNumber',{literal(student_numbers[0])}))))
FROM inspection_records r WHERE r.id='{record_id}';
INSERT INTO weekly_report_version_records(report_version_id,inspection_record_id,source_submission_id,source_revision_no,record_version,included_data_json)
VALUES ('{version_id}','{record_id}','{submission_id}',1,2,'{{"typeCode":"CLASSROOM_HYGIENE","details":{{"result":"UNQUALIFIED"}}}}');
UPDATE discipline_cases
SET evidence=jsonb_set(evidence #- '{{student,id}}','{{sources}}',jsonb_build_array(jsonb_build_object('week',1,'version',1,'record','{record_id}')))
WHERE id='{owner_id}';
''')
        listing(owner, personal, [owner_id])
        listing(peer, personal, [peer_id])
        error(peer, personal + f'/{owner_id}/preview', 404, 'DOCUMENT_NOT_FOUND')

        # An explicit empty responsibility list in a modern, removable record
        # must suppress the original responsibility carried by the source revision.
        newest = str(uuid.uuid4())
        sql(f'''INSERT INTO weekly_report_versions(id,report_id,version_no,content_json,source_fingerprint,created_by)
                     SELECT '{newest}',report_id,3,'{{}}',repeat('2',64),created_by
                     FROM weekly_report_versions WHERE id='{version_id}';
                  INSERT INTO weekly_report_version_records(report_version_id,inspection_record_id,source_submission_id,source_revision_no,record_version,included_data_json)
                  VALUES ('{newest}','{record_id}','{submission_id}',1,2,'{{"typeCode":"LATE_RETURN","responsibleStudents":[]}}');
                  UPDATE discipline_cases SET evidence=jsonb_set(evidence,'{{sources,0,version}}','3') WHERE id='{owner_id}';''')
        listing(owner, personal, [])
        listing(peer, personal, [peer_id])
    case('historical collective source must keep archived owner access without report responsibility array', historical_collective_snapshot)

    print(f'Student documents real API: {len(checks)} passed, {len(failures)} failed', flush=True)
    if failures:
        raise SystemExit(1)


def port():
    with socket.socket() as probe:
        probe.bind(('127.0.0.1', 0))
        return probe.getsockname()[1]


def run(command, env):
    result = subprocess.run(command, cwd=REPO, env=env, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, text=True)
    if result.returncode:
        diagnostic = result.stderr
        for key, value in env.items():
            if value and any(part in key for part in ('PASSWORD', 'SECRET', 'DATABASE_URL', 'MC_HOST')):
                diagnostic = diagnostic.replace(value, '[redacted]')
        raise RuntimeError(f'{pathlib.Path(command[0]).name} failed: {diagnostic[-1200:]}')


def stop_process(process):
    if process.poll() is None:
        process.terminate()
    try:
        process.wait(10)
    except subprocess.TimeoutExpired:
        process.kill()
        process.wait()


def wait_for(url, process):
    for _ in range(150):
        if process.poll() is not None:
            raise RuntimeError(f'{process.args[0]} exited with status {process.returncode}')
        try:
            with OPENER.open(url, timeout=0.5) as response:
                if response.status == 200:
                    return
        except OSError:
            time.sleep(0.2)
    raise RuntimeError(f'Disposable service did not become ready at {url}')


def provision():
    for tool in ('initdb', 'pg_ctl', 'createdb', 'psql', 'go', 'minio', 'mc', 'soffice', 'pdftoppm'):
        if not shutil.which(tool):
            raise SystemExit(f'Missing required tool: {tool}')
    ignored = ('PG', 'MINIO_', 'DATABASE_URL', 'BOOTSTRAP_ADMIN_', 'STUDENT_',
               'JWT_SECRET', 'HTTP_ADDR', 'TRUSTED_PROXY_', 'COOKIE_SECURE')
    env = {key: value for key, value in os.environ.items() if not key.startswith(ignored)}
    env.update(NO_PROXY='localhost,127.0.0.1', no_proxy='localhost,127.0.0.1')
    with contextlib.ExitStack() as cleanup:
        temporary = pathlib.Path(cleanup.enter_context(tempfile.TemporaryDirectory(prefix='student-docs-test-')))
        pg_port, object_port, console_port, api_port = (port() for _ in range(4))
        pg_path = temporary / 'postgres'
        pg_password = secrets.token_hex(24)
        pg_password_file = temporary / 'pg-password'
        pg_password_file.write_text(pg_password)
        pg_password_file.chmod(0o600)
        run(['initdb', '-D', pg_path, '-U', 'isolated_test', '-A', 'scram-sha-256',
             '--pwfile', pg_password_file, '--locale=C', '--encoding=UTF8'], env)
        pg_password_file.unlink()
        run(['pg_ctl', '-D', pg_path, '-l', temporary / 'postgres.log', '-w', '-o',
             f'-h 127.0.0.1 -p {pg_port} -k {temporary}', 'start'], env)
        cleanup.callback(run, ['pg_ctl', '-D', pg_path, '-m', 'fast', '-w', 'stop'], env)
        env.update(PGHOST='127.0.0.1', PGPORT=str(pg_port), PGUSER='isolated_test', PGPASSWORD=pg_password)
        run(['createdb', 'student_documents_test'], env)
        env.update(PGDATABASE='student_documents_test', MIGRATIONS_DIR=str(REPO / 'migrations'))
        run(['sh', str(REPO / 'scripts/migrate.sh')], env)
        env.update(MINIO_ROOT_USER='isolated-test', MINIO_ROOT_PASSWORD=secrets.token_hex(24))
        object_log = cleanup.enter_context((temporary / 'minio.log').open('w'))
        objects = subprocess.Popen(['minio', 'server', temporary / 'objects', '--address',
                                    f'127.0.0.1:{object_port}', '--console-address', f'127.0.0.1:{console_port}'],
                                   env=env, stdout=object_log, stderr=object_log)
        cleanup.callback(stop_process, objects)
        wait_for(f'http://127.0.0.1:{object_port}/minio/health/ready', objects)
        env['MC_HOST_fixture'] = f"http://{env['MINIO_ROOT_USER']}:{env['MINIO_ROOT_PASSWORD']}@127.0.0.1:{object_port}"
        mc_config = temporary / 'mc'
        mc = ['mc', '--config-dir', mc_config]
        bucket = 'files-' + secrets.token_hex(5)
        run([*mc, 'mb', 'fixture/' + bucket], env)
        run([*mc, 'version', 'enable', 'fixture/' + bucket], env)
        object_password = secrets.token_hex(24)
        run([*mc, 'admin', 'user', 'add', 'fixture', 'student-documents-app', object_password], env)
        policy = temporary / 'policy.json'
        policy.write_text((REPO / 'minio/app-policy.json').read_text().replace('BUCKET_PLACEHOLDER', bucket))
        run([*mc, 'admin', 'policy', 'create', 'fixture', 'student-documents-app', policy], env)
        run([*mc, 'admin', 'policy', 'attach', 'fixture', 'student-documents-app', '--user', 'student-documents-app'], env)
        api_url = f'http://127.0.0.1:{api_port}'
        env.update(
            VERIFY_STUDENT_DOCS_API=api_url, QA_MC_CONFIG=str(mc_config), HTTP_ADDR=f'127.0.0.1:{api_port}',
            DATABASE_URL=f'postgres://isolated_test:{pg_password}@127.0.0.1:{pg_port}/student_documents_test?sslmode=disable',
            JWT_SECRET=secrets.token_hex(32), BOOTSTRAP_ADMIN_LOGIN='qa-main', BOOTSTRAP_ADMIN_NAME='Synthetic admin',
            BOOTSTRAP_ADMIN_PASSWORD=secrets.token_hex(24), STUDENT_DEFAULT_PASSWORD=secrets.token_hex(12),
            MINIO_ACCESS_KEY='student-documents-app', MINIO_SECRET_KEY=object_password, MINIO_USE_TLS='false',
            MINIO_BUCKET=bucket, MINIO_ENDPOINT=f'127.0.0.1:{object_port}',
            MINIO_CONNECT_TIMEOUT='2s', MINIO_OPERATION_TIMEOUT='5s', MINIO_MAX_FILE_SIZE_BYTES='16777216',
            COOKIE_SECURE='false', TRUSTED_PROXY_CIDRS='', GIN_MODE='release', XDG_CACHE_HOME=str(temporary / 'cache'),
        )
        run(['go', 'test', '-count=1', './internal/documentpreview', '-run', '^TestDocumentPreviewRealConversionAndMinIO$'],
            dict(env, TEST_MINIO_ENDPOINT=env['MINIO_ENDPOINT'], TEST_MINIO_ACCESS_KEY=env['MINIO_ROOT_USER'],
                 TEST_MINIO_SECRET_KEY=env['MINIO_ROOT_PASSWORD'], TEST_MINIO_USE_TLS='false'))
        run(['go', 'build', '-o', temporary / 'api', './cmd/api'], env)
        api_log = cleanup.enter_context((temporary / 'api.log').open('w'))
        api_env = {key: value for key, value in env.items() if key not in
                   ('MINIO_ROOT_USER', 'MINIO_ROOT_PASSWORD', 'MC_HOST_fixture', 'PGPASSWORD')}
        api_process = subprocess.Popen([temporary / 'api'], env=api_env, stdout=api_log, stderr=api_log)
        cleanup.callback(stop_process, api_process)
        wait_for(api_url + '/health/ready', api_process)
        print('Disposable PostgreSQL, MinIO with application policy and API are ready.', flush=True)

        # Only the fixture and object-fault helpers receive scratch credentials.
        for key in tuple(os.environ):
            if key.startswith(ignored):
                os.environ.pop(key)
        os.environ.update(env)
        main()


if __name__ == '__main__':
    provision()
