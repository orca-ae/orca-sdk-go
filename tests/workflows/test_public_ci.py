# Copyright The Orca Authors
# SPDX-License-Identifier: Apache-2.0

import pathlib
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[2]
WORKFLOWS = ROOT / '.github/workflows'
CI = (WORKFLOWS / 'ci.yml').read_text()


class PublicCI(unittest.TestCase):
    def test_read_only_checks(self):
        self.assertEqual(sorted(p.name for p in WORKFLOWS.iterdir()), ['ci.yml'])
        self.assertIn('\npermissions:\n  contents: read\n\n', CI)
        self.assertEqual(CI.count('permissions:'), 1)
        self.assertNotRegex(CI.lower(), r'secrets\b|vars\b|environment:|pull_request_target:|workflow_run:')
        self.assertEqual(CI.count('runs-on:'), CI.count('runs-on: ubuntu-latest'))
        self.assertEqual(CI.count('runs-on:'), CI.count('timeout-minutes:'))

    def test_action_pins_and_checkout(self):
        for line in CI.splitlines():
            if 'uses:' in line:
                self.assertRegex(line, r'@[a-f0-9]{40} # v\d+\.\d+\.\d+$')
        self.assertGreater(CI.count('actions/checkout@'), 0)
        self.assertEqual(CI.count('actions/checkout@'), CI.count('persist-credentials: false'))

    def test_secretless_pr_compilation_coverage_remains(self):
        lint = (ROOT / 'scripts/lint').read_text()
        self.assertIn('go vet -tags e2e ./...', lint)
        self.assertIn('  pull_request:', CI)
        self.assertIn('run: ./scripts/lint', CI)
        self.assertNotIn('secrets.', CI)


if __name__ == '__main__':
    unittest.main()
