"""Regression: cold OpenCode inventory must not leave duplicate Mirage pins."""
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parent.parent
OLD = "github:MrGray17/Mirage#v1.5.0-beta.1::path:integrations/opencode-plugin"
CURRENT = "github:MrGray17/Mirage#v1.5.0::path:integrations/opencode-plugin"
TARGET = "github:MrGray17/Mirage#v1.5.1::path:integrations/opencode-plugin"
OTHER = "some-unrelated-plugin"

FAKE = '''#!/usr/bin/env python3
import json, os, pathlib, sys
state = pathlib.Path(os.environ["MIRAGE_UPGRADE_STATE"])
plugins = json.loads(state.read_text())["plugins"]
args = sys.argv[1:]
if args == ["debug", "config", "--standalone"]:
    if os.environ.get("MIRAGE_UPGRADE_FAIL") == "malformed":
        print("not-json SENSITIVE_CONFIGURATION_SENTINEL"); sys.exit(0)
    if os.environ.get("MIRAGE_UPGRADE_FAIL"): sys.exit(7)
    print(json.dumps([{"type":"document", "info":{"plugins":plugins, "provider":{"apiKey":"SENSITIVE_CONFIGURATION_SENTINEL"}}}]))
elif args[:2] == ["plugin", "remove"]:
    state.write_text(json.dumps({"plugins": [p for p in plugins if p != args[2]]}))
elif args[:2] == ["plugin", "add"]:
    state.write_text(json.dumps({"plugins": plugins + [args[2]]}))
else:
    sys.exit("Do not consult asynchronous service inventory during upgrade")
'''

WINDOWS = r'''
$ErrorActionPreference = 'Stop'
$tokens = $null; $errors = $null
$ast = [System.Management.Automation.Language.Parser]::ParseFile($env:MIRAGE_UPGRADE_SOURCE, [ref]$tokens, [ref]$errors)
if ($errors.Count) { throw 'Invalid installer' }
$function = $ast.Find({param($node) $node -is [System.Management.Automation.Language.FunctionDefinitionAst] -and $node.Name -eq 'Install-MiragePlugin'}, $true)
Invoke-Expression $function.Extent.Text
$Version = '1.5.1'; $Only = 'opencode'
function opencode {
    $document = Get-Content -LiteralPath $env:MIRAGE_UPGRADE_STATE -Raw | ConvertFrom-Json
    $plugins = @($document.plugins)
    if (($args -join ' ') -eq 'debug config --standalone') {
        if ($env:MIRAGE_UPGRADE_FAIL -eq 'malformed') { Write-Output 'not-json SENSITIVE_CONFIGURATION_SENTINEL'; & cmd.exe /c exit 0; return }
        if ($env:MIRAGE_UPGRADE_FAIL) { & cmd.exe /c exit 7; return }
        ConvertTo-Json -InputObject @(@{type='document'; info=@{plugins=$plugins; provider=@{apiKey='SENSITIVE_CONFIGURATION_SENTINEL'}}}) -Depth 5
    } elseif (($args[0..1] -join ' ') -eq 'plugin remove') {
        $source = $args[2]
        $plugins = @($plugins | Where-Object { $_ -cne $source })
        [IO.File]::WriteAllText($env:MIRAGE_UPGRADE_STATE, (ConvertTo-Json -InputObject @{plugins=$plugins} -Depth 5))
    } elseif (($args[0..1] -join ' ') -eq 'plugin add') {
        $plugins += $args[2]
        [IO.File]::WriteAllText($env:MIRAGE_UPGRADE_STATE, (ConvertTo-Json -InputObject @{plugins=$plugins} -Depth 5))
    } else { throw 'Do not consult asynchronous inventory during upgrade' }
    & cmd.exe /c exit 0
}
Install-MiragePlugin opencode
'''


class PluginUpgradeTests(unittest.TestCase):
    def exercise(self, plugins, fail=False):
        with tempfile.TemporaryDirectory() as directory:
            directory = Path(directory)
            state = directory / "state.json"
            state.write_text(json.dumps({"plugins": plugins}), encoding="utf-8")
            env = dict(os.environ, MIRAGE_UPGRADE_STATE=str(state))
            if fail:
                env["MIRAGE_UPGRADE_FAIL"] = str(fail)
            if os.name == "nt":
                env["MIRAGE_UPGRADE_SOURCE"] = str(ROOT / "scripts/install-plugin.ps1")
                driver = directory / "test.ps1"
                driver.write_text(WINDOWS, encoding="utf-8")
                command = ["powershell.exe", "-NoProfile", "-File", str(driver)]
            else:
                cli = directory / "opencode"
                cli.write_text(FAKE, encoding="utf-8")
                cli.chmod(0o700)
                env["PATH"] = str(directory) + os.pathsep + env["PATH"]
                source = (ROOT / "scripts/install-plugin.sh").read_text()
                function = source.split("install_harness() {", 1)[1].split("\nfound=0", 1)[0]
                driver = directory / "test.sh"
                driver.write_text("set -euo pipefail\nversion=1.5.1\nharness=opencode\ninstall_harness() {" + function + "\ninstall_harness opencode\n")
                command = ["bash", str(driver)]
            result = subprocess.run(command, env=env, capture_output=True, text=True, timeout=30)
            self.assertNotIn("SENSITIVE_CONFIGURATION_SENTINEL", result.stdout + result.stderr)
            if fail:
                self.assertNotEqual(result.returncode, 0)
                self.assertEqual(json.loads(state.read_text())["plugins"], plugins)
            else:
                self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
                self.assertEqual(json.loads(state.read_text())["plugins"], [OTHER, TARGET])

    def test_cold_duplicate_upgrade_preserves_other_plugins(self):
        self.exercise([OLD, OTHER, CURRENT, OLD])

    def test_first_install(self):
        self.exercise([OTHER])

    def test_configuration_failure_has_no_mutation(self):
        self.exercise([OLD, OTHER], fail=True)

    def test_malformed_configuration_has_no_mutation_or_disclosure(self):
        self.exercise([OLD, OTHER], fail="malformed")


if __name__ == "__main__":
    unittest.main()
