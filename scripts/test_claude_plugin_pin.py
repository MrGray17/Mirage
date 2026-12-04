"""Exercise the real installer function: replace only Mirage and pin its tag."""
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parent.parent
FAKE = r'''#!/usr/bin/env python3
import json, os, pathlib, sys
path = pathlib.Path(os.environ['MIRAGE_PIN_STATE'])
state = json.loads(path.read_text())
args = sys.argv[1:]
state['calls'].append(args)
if args == ['plugin', 'list']:
    print('\n'.join(state['plugins']))
elif args == ['plugin', 'marketplace', 'list']:
    print('\n'.join(state['marketplaces']))
elif args[:2] in (['plugin', 'uninstall'], ['plugin', 'remove']):
    assert args[2] == 'mirage@mirage-marketplace', args
    state['plugins'].remove(args[2])
elif args[:3] == ['plugin', 'marketplace', 'remove']:
    assert args[3] == 'mirage-marketplace', args
    del state['marketplaces'][args[3]]
elif args[:3] == ['plugin', 'marketplace', 'add']:
    assert args[3] == 'MrGray17/Mirage#v1.5.1', args
    assert 'mirage-marketplace' not in state['marketplaces'], state
    state['marketplaces']['mirage-marketplace'] = args[3]
elif args[:2] == ['plugin', 'install']:
    assert args[2] == 'mirage@mirage-marketplace', args
    assert state['marketplaces']['mirage-marketplace'] == 'MrGray17/Mirage#v1.5.1', state
    assert args[2] not in state['plugins'], state
    state['plugins'].append(args[2])
else:
    raise AssertionError(args)
path.write_text(json.dumps(state))
'''

PS_DRIVER = r'''
$ErrorActionPreference = 'Stop'
$tokens = $null; $errors = $null
$ast = [System.Management.Automation.Language.Parser]::ParseFile($env:MIRAGE_PIN_SOURCE, [ref]$tokens, [ref]$errors)
if ($errors.Count) { throw 'Invalid installer' }
$function = $ast.Find({param($node) $node -is [System.Management.Automation.Language.FunctionDefinitionAst] -and $node.Name -eq 'Install-MiragePlugin'}, $true)
Invoke-Expression $function.Extent.Text
$Version = '1.5.1'; $Only = 'claude'
function claude { & $env:MIRAGE_PIN_PYTHON $env:MIRAGE_PIN_FAKE @args }
Install-MiragePlugin claude
'''


class ClaudePinTests(unittest.TestCase):
    def exercise(self, existing):
        with tempfile.TemporaryDirectory() as temporary:
            directory = Path(temporary)
            state = directory / 'state.json'
            initial = {'plugins': ['other@other-marketplace'], 'marketplaces': {'other-marketplace': 'other/source#stable'}, 'calls': []}
            if existing:
                initial['plugins'].append('mirage@mirage-marketplace')
                initial['marketplaces']['mirage-marketplace'] = 'MrGray17/Mirage#v1.4.4'
            state.write_text(json.dumps(initial), encoding='utf-8')
            fake = directory / ('fake.py' if os.name == 'nt' else 'claude')
            fake.write_text(FAKE, encoding='utf-8')
            fake.chmod(0o700)
            env = dict(os.environ, MIRAGE_PIN_STATE=str(state), MIRAGE_PIN_FAKE=str(fake), MIRAGE_PIN_PYTHON=sys.executable)
            if os.name == 'nt':
                env['MIRAGE_PIN_SOURCE'] = str(ROOT / 'scripts/install-plugin.ps1')
                driver = directory / 'driver.ps1'
                driver.write_text(PS_DRIVER, encoding='utf-8')
                command = ['powershell.exe', '-NoProfile', '-File', str(driver)]
            else:
                env['PATH'] = str(directory) + os.pathsep + env['PATH']
                source = (ROOT / 'scripts/install-plugin.sh').read_text(encoding='utf-8')
                function = source.split('install_harness() {', 1)[1].split('\nfound=0', 1)[0]
                driver = directory / 'driver.sh'
                driver.write_text('set -euo pipefail\nversion=1.5.1\nharness=claude\ninstall_harness() {' + function + '\ninstall_harness claude\n', encoding='utf-8')
                command = ['bash', str(driver)]
            # Repeating the real entry point must retain exactly one pinned registration.
            for _ in range(2):
                result = subprocess.run(command, env=env, capture_output=True, text=True, timeout=30)
                self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
                current = json.loads(state.read_text())
                self.assertCountEqual(current['plugins'], ['other@other-marketplace', 'mirage@mirage-marketplace'])
                self.assertEqual(current['marketplaces'], {'other-marketplace': 'other/source#stable', 'mirage-marketplace': 'MrGray17/Mirage#v1.5.1'})

    def test_fresh_install_and_repeat(self):
        self.exercise(False)

    def test_upgrade_and_repeat(self):
        self.exercise(True)


if __name__ == '__main__':
    unittest.main()
