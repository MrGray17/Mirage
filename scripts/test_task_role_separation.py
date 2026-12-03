#!/usr/bin/env python3
"""Run a disposable signer/executor/agent filesystem-identity acceptance check."""
import errno
import json
import os
from pathlib import Path
import pty
import select
import shlex
import shutil
import subprocess
import sys
import tempfile
import time


def main():
    if os.geteuid() != 0 or len(sys.argv) != 7:
        raise SystemExit('Requires root: SCRIPT BINARY SIGNER_UID SIGNER_GID DOCKER_HOST IMAGE HELPER')
    source = Path(sys.argv[1]).resolve(strict=True)
    signer_uid, signer_gid = int(sys.argv[2]), int(sys.argv[3])
    executor, group = 65533, 65533
    if signer_uid in (0, executor, 65534) or signer_gid in (0, group, 65534):
        raise SystemExit('Use a non-root signer with UID/GID distinct from fixture IDs 65533 and 65534')
    host, image, helper = sys.argv[4:]
    if not host.startswith('unix:///'):
        raise SystemExit('A preconfigured local rootless Docker socket is required')
    base = Path(tempfile.mkdtemp(prefix='mirage-role-acceptance-', dir='/var/tmp'))
    base.chmod(0o755)
    success = False
    agent = 65534

    def directory(name, owner=0, gid=0, mode=0o700):
        path = base / name
        path.mkdir(mode=mode)
        os.chown(path, owner, gid)
        path.chmod(mode)
        return path

    def write(path, data, owner=0, gid=0, mode=0o600):
        path.write_bytes(data if isinstance(data, bytes) else data.encode())
        os.chown(path, owner, gid)
        path.chmod(mode)

    tools = directory('bin', mode=0o755)
    config = directory('config', mode=0o755)
    project = directory('project', executor, signer_gid, 0o750)
    exchange = directory('executor', executor, signer_gid, 0o750)
    ledger = exchange / 'ledger'
    ledger.mkdir(mode=0o700)
    os.chown(ledger, executor, group)
    signer = directory('signer', signer_uid, signer_gid)
    untrusted = directory('agent', agent, agent, 0o755)
    exec_tmp = directory('executor-tmp', executor, group)
    sign_tmp = directory('signer-tmp', signer_uid, signer_gid)
    docker_config = config / 'docker'
    docker_config.mkdir(mode=0o755)
    write(docker_config / 'config.json', '{}', mode=0o644)
    binary = tools / 'mirage'
    write(binary, source.read_bytes(), mode=0o555)
    # Explicitly whitelist exactly this operator-selected repository for the
    # cross-owner signer. Global/system configuration remains disabled.
    write(tools / 'git', '#!/bin/sh\nexec /usr/bin/git -c '+shlex.quote('safe.directory='+str(project))+' "$@"\n', mode=0o555)
    environment = {'PATH':str(tools)+':/usr/bin:/bin', 'HOME':'/nonexistent',
                   'LC_ALL':'C.UTF-8', 'DOCKER_HOST':host, 'DOCKER_CONFIG':str(docker_config),
                   'GIT_CONFIG_NOSYSTEM':'1', 'GIT_CONFIG_GLOBAL':'/dev/null',
                   'GIT_TERMINAL_PROMPT':'0', 'GIT_OPTIONAL_LOCKS':'0'}

    def env(uid):
        return dict(environment, TMPDIR=str(sign_tmp if uid == signer_uid else exec_tmp))

    def run(argv, uid=executor, gid=group, ok=True):
        result = subprocess.run([str(x) for x in argv], user=uid, group=gid,
                                extra_groups=[], env=env(uid), capture_output=True, timeout=180)
        if (result.returncode == 0) != ok:
            # Never dump arbitrary output: a failed read-protection check could
            # otherwise expose the private key it was intended to protect.
            raise AssertionError('Unexpected command result: '+str(argv[0])+' exit='+str(result.returncode))
        return result.stdout

    def git(*args):
        return run([tools/'git', '--no-optional-locks', '-C', project, *args]).strip()

    def interactive(argv):
        master, slave = pty.openpty()
        child = subprocess.Popen([str(x) for x in argv], user=signer_uid, group=signer_gid, extra_groups=[],
                                 env=env(signer_uid), stdin=slave, stdout=slave, stderr=slave,
                                 start_new_session=True)
        os.close(slave)
        transcript = bytearray()
        answered = False
        try:
            deadline = time.monotonic()+180
            while time.monotonic() < deadline:
                if select.select([master], [], [], .2)[0]:
                    try:
                        chunk = os.read(master, 4096)
                    except OSError as exc:
                        if exc.errno == errno.EIO: break
                        raise
                    if not chunk: break
                    transcript.extend(chunk)
                    if len(transcript) > 512*1024: raise AssertionError('Review exceeded limit')
                    if not answered and b'Type authorize and press Enter' in transcript:
                        os.write(master, b'authorize\n')
                        answered = True
                if child.poll() is not None: break
            if child.poll() is None: child.terminate()
            code = child.wait(timeout=15)
            if code or not answered:
                write(signer/'failure.log', bytes(transcript))
                raise AssertionError('Protected signer failed; private diagnostic retained')
        finally:
            if child.poll() is None:
                child.kill()
                child.wait()
            os.close(master)

    try:
        info = json.loads(run(['/usr/bin/docker','info','--format','{{json .SecurityOptions}}'],uid=signer_uid,gid=signer_gid))
        assert any('rootless' in item for item in info), 'The daemon must be rootless'
        git('init','-b','main')
        write(project/'a.txt', 'before\n', executor, group, 0o644)
        git('add','-A')
        git('-c','user.name=Fixture','-c','user.email=fixture@example.invalid','commit','-m','base')
        before = git('rev-parse','HEAD')
        index = (project/'.git/index').read_bytes()
        policy = config/'policy.json'
        write(policy,json.dumps({'version':'mirage.write-policy/v1','write_allow':['/workspace/a.txt'],
                                 'write_deny':[],'max_authority_seconds':600}),mode=0o644)
        request = untrusted/'request.json'
        request_text = json.dumps({'changes':[{'operation':'MODIFY','file':'a.txt','content':'after\n'}]})
        run(['/usr/bin/python3','-c','import pathlib,sys;pathlib.Path(sys.argv[1]).write_text(sys.argv[2])',request,request_text],uid=agent,gid=agent)
        private, signer_public, public = signer/'private.pem', signer/'public.pem', config/'public.pem'
        run([binary,'attest','keygen','--private',private,'--public',signer_public],uid=signer_uid,gid=signer_gid)
        write(public,signer_public.read_bytes(),mode=0o644)
        common = ['--workspace',project,'--policy',policy,'--request',request]
        plan = exchange/'plan.json'
        write(plan,run([binary,'task-publication','prepare',*common]),executor,signer_gid,0o640)
        prepared = json.loads(plan.read_bytes())
        run([binary,'task-publication','begin',*common,'--plan',plan,'--ledger',ledger])
        recipe = ['--validation-image',image,'--validation-helper',helper,'--validation-timeout','60s',
                  '--validation-arg','/bin/sh','--validation-arg=-c','--validation-arg=test "$(cat a.txt)" = after']
        approval = exchange/'approval.json'
        signer_approval = signer/'approval.json'
        interactive([binary,'task-publication','authorize',*common,'--plan',plan,
                     '--key',private,'--approval',signer_approval,*recipe])
        # The protected signer delivers the exact signed bytes to the executor;
        # ownership transfer changes access, never envelope contents.
        signed_bytes = signer_approval.read_bytes()
        write(approval,signed_bytes,executor,group)
        assert approval.read_bytes() == signed_bytes
        for uid,gid,path in [(agent,agent,private),(executor,group,private),
                             (agent,agent,approval),(agent,agent,plan),(agent,agent,project/'.git/HEAD')]:
            run(['/usr/bin/cat',path],uid=uid,gid=gid,ok=False)
        for path in [project/'a.txt',policy,tools/'git']:
            run(['/usr/bin/python3','-c','import pathlib,sys;pathlib.Path(sys.argv[1]).write_text("forbidden")',path],uid=agent,gid=agent,ok=False)
        run(['/usr/bin/ls',ledger],uid=agent,gid=agent,ok=False)
        run(['/usr/bin/docker','info'],uid=agent,gid=agent,ok=False)
        run(['/usr/bin/docker','info'],uid=executor,gid=group,ok=False)
        publish = [binary,'task-publication','publish',*common,'--plan',plan,
                   '--key',public,'--approval',approval,'--ledger',ledger,*recipe]
        run(publish,uid=agent,gid=agent,ok=False)
        assert not list(ledger.glob('*.spent'))
        observed = json.loads(run(publish))
        assert observed['outcome'] == 'PUBLISHED_OBSERVED'
        assert git('rev-parse',prepared['target_ref']).decode() == prepared['commit_oid']
        assert git('rev-parse','HEAD') == before
        assert (project/'.git/index').read_bytes() == index
        assert (project/'a.txt').read_bytes() == b'before\n'
        run(publish,ok=False)
        assert len(list(ledger.glob('*.spent'))) == 1
        print('PASS separate unprivileged signer/executor/agent UIDs; signer-key, approval, ledger, source and configuration access denied; validated publication and replay checks passed')
        success = True
    finally:
        if success:
            assert base.parent == Path('/var/tmp') and base.name.startswith('mirage-role-acceptance-')
            shutil.rmtree(base)
        else:
            print('Qualification failed; protected fixture retained at '+str(base),file=sys.stderr)

if __name__ == '__main__':
    main()