from deploy import manage
import tempfile
from pathlib import Path
import unittest

class BootTests(unittest.TestCase):
    def test_reversible(self):
        for before in (b'#!/bin/sh\nexit 0\n', b'#!/bin/sh\necho ok'):
            enabled=manage.boot(before,True)
            self.assertEqual(manage.boot(enabled,True),enabled)
            self.assertEqual(manage.boot(enabled,False),before)
            self.assertEqual(manage.boot(enabled+b'# later\n',False),before+b'# later\n')
    def test_reject_ambiguous(self):
        for bad in (manage.BLOCK*2,manage.BLOCK[:-8]):
            with self.assertRaises(RuntimeError):manage.boot(bad,False)
    def test_atomic(self):
        with tempfile.TemporaryDirectory() as d:
            p=Path(d)/'state'
            manage.atomic(p,b'one')
            manage.atomic(p,b'two')
            self.assertEqual(p.read_bytes(),b'two')
            self.assertEqual(p.stat().st_mode&0o777,0o600)

    def test_trial_guard(self):
        from unittest.mock import patch,call
        command=b'argv[]=/usr/bin/python3 -I -B /run/ac204-nas-ui/session.py rollback ;'
        for loaded,cmd in [(True,command),(False,b'other'),(False,command)]:
            with patch.object(manage,'active_gui',return_value=loaded),patch.object(manage,'ctl',side_effect=[b'active',cmd,b'']) as ctl:
                stop=call('stop','nas-ui-rollback.timer')
                if loaded or cmd!=command:
                    with self.assertRaises(RuntimeError):
                        manage.retire_guard()
                    self.assertNotIn(stop,ctl.call_args_list)
                else:
                    manage.retire_guard()
                    self.assertIn(stop,ctl.call_args_list)

    def test_keep_manual_resets_override_even_when_stop_fails(self):
        from unittest.mock import patch,call
        with tempfile.TemporaryDirectory() as d:
            root=Path(d)
            with patch.object(manage,'Path',return_value=root),patch.object(manage,'ctl',side_effect=[b'',b'',RuntimeError('stop'),b'']) as ctl:
                with self.assertRaises(RuntimeError):
                    manage.stop_worker(True)
                self.assertFalse(list(root.rglob('*.conf')))
                self.assertEqual(ctl.call_args_list[-1],call('daemon-reload'))
