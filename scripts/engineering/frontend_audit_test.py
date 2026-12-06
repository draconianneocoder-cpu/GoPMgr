# SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
# SPDX-License-Identifier: GPL-3.0-or-later
"""A high production advisory fails the audit; the same advisory in dev does not."""
import json
import pathlib
import subprocess
import sys
import tempfile
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[2]
AUDIT = ROOT / 'scripts/engineering/frontend_audit.py'
# lodash 4.17.20 has one high advisory and no critical advisory (checked
# 2026-12-05). Raising the gate to critical would accept it.
LODASH = '4.17.20'


class FrontendAuditTests(unittest.TestCase):
    def test_high_production_advisory_fails_and_dev_only_does_not(self):
        self.assertNotEqual(self.audit({'dependencies': {'lodash': LODASH}}), 0)
        self.assertEqual(self.audit({'devDependencies': {'lodash': LODASH}}), 0)

    def audit(self, deps):
        with tempfile.TemporaryDirectory(prefix='frontend-audit-') as directory:
            root = pathlib.Path(directory)
            (root / 'package.json').write_text(json.dumps({
                'name': 'audit-fixture', 'version': '1.0.0', **deps}) + '\n')
            install = subprocess.run(
                ['npm', 'install', '--package-lock-only', '--ignore-scripts'],
                cwd=root, capture_output=True, text=True, timeout=180)
            self.assertEqual(install.returncode, 0, install.stderr)
            result = subprocess.run(
                [sys.executable, '-B', str(AUDIT), '--directory', str(root)],
                capture_output=True, text=True, timeout=180)
        return result.returncode


if __name__ == '__main__':
    unittest.main()
