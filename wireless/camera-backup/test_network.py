from pathlib import Path
import json
import tempfile
import unittest
from unittest.mock import patch
import network


class NetworkTests(unittest.TestCase):
    def test_station_and_active_phone_are_left_alone(self):
        for mode, peers in [('managed', b''), ('AP', b'Station connected')]:
            with patch.object(network, 'stage') as stage, patch.object(network, 'mode',return_value=mode), patch.object(network,'run',return_value=peers):
                with self.assertRaises(RuntimeError):
                    network.start_station()
                stage.assert_not_called()

    def test_only_staged_files_change(self):
        with tempfile.TemporaryDirectory() as d:
            root=Path(d)
            wifi=root/'wifi'
            wifi.mkdir()
            prior=wifi/'wpa_supplicant.conf'
            prior.write_text('network=example')
            defaults=root/'defaults'
            defaults.write_text('{"common_features":{"feature_start_sta_mode":0}}')
            lease=root/'network'
            with patch.multiple(network,ROOT=root,WIFI=wifi,ORIG=defaults,LEASE=lease,DROP=root/'overlay'),patch.object(network,'ctl',return_value=b''):
                network.stage()
                self.assertEqual(json.loads((lease/'features').read_text())['common_features']['feature_start_sta_mode'],1)
                self.assertEqual(json.loads(defaults.read_text())['common_features']['feature_start_sta_mode'],0)
                self.assertNotIn('network=',(lease/'wifi'/prior.name).read_text())
                self.assertEqual(prior.read_text(),'network=example')
                self.assertEqual(lease.stat().st_mode&0o077,0)

    def test_failed_ap_verification_keeps_obligation(self):
        with tempfile.TemporaryDirectory() as d:
            root=Path(d)
            lease=root/'network'
            lease.mkdir()
            drop=root/'wifi.conf'
            drop.write_text(network.RULE)
            with patch.multiple(network,LEASE=lease,DROP=drop),patch.object(network,'ctl',return_value=b'123'),patch.object(network.os.path,'samefile',return_value=True),patch.object(network,'wait_for',side_effect=TimeoutError):
                with self.assertRaises(TimeoutError):
                    network.recover()
                self.assertFalse(drop.exists())
                self.assertTrue(lease.exists())

    def test_do_not_remove_foreign_override(self):
        with tempfile.TemporaryDirectory() as d:
            root=Path(d)
            drop=root/'wifi.conf'
            drop.write_text('another service')
            with patch.multiple(network,LEASE=root,DROP=drop),patch.object(network,'ctl') as ctl:
                with self.assertRaises(RuntimeError):
                    network.recover()
                ctl.assert_not_called()
                self.assertTrue(drop.exists())

class StaticNetworkTests(unittest.TestCase):
    def test_address_and_dns_recovery(self):
        with tempfile.TemporaryDirectory() as tmp:
            root=Path(tmp)
            resolver=root/'resolver'
            resolver.write_text('original')
            with patch.multiple(network,LEASE=root,RESOLVER=resolver),patch.object(network,'run') as run:
                network.static_link({'Address':'192.168.1.6/24','Gateway':'192.168.1.1','DNS':'192.168.1.1'})
                self.assertIn('192.168.1.1',resolver.read_text())
                self.assertEqual(run.call_args_list[0].args[0],'arping')
                network.reset_static()
                self.assertEqual(resolver.read_text(),'original')
                with self.assertRaises(ValueError):
                    network.static_link({'Address':'192.168.1.255/24'})
