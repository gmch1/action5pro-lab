import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import session
import scanout


class SessionTests(unittest.TestCase):
    def setUp(self):
        self.item = dict(creator_func_name='gui_image_loader_create',
                         plugin=str(session.IMAGE), parameter=['image_loader_id=1;'])

    def test_only_image_path_changes(self):
        data = dict(plugins_configs=[{'creator_func_name':'other'}, self.item])
        out = json.loads(session.config(json.dumps(data), '/run/ui.so'))
        self.assertEqual(out['plugins_configs'][1].pop('plugin'), '/run/ui.so')
        self.item.pop('plugin')
        self.assertEqual(out, data)

    def test_foreign_and_duplicate_loaders_rejected(self):
        for items in ([], [self.item,self.item], [dict(self.item,plugin='/other')]):
            with self.assertRaises(RuntimeError):
                session.config(json.dumps(dict(plugins_configs=items)), '/run/ui.so')

    def test_rollback_leaves_foreign_override_alone(self):
        with tempfile.TemporaryDirectory() as folder, patch.object(session,'ctl') as ctl:
            path=Path(folder)/'override.conf'
            path.write_text('different')
            with patch.object(session,'DROP',path), self.assertRaises(RuntimeError):
                session.detach()
            self.assertEqual(path.read_text(), 'different')
            ctl.assert_not_called()

    def test_rollback_defers_while_recording(self):
        with patch.object(session,'detach') as detach, patch.object(session,'busy',return_value=True), \
                patch.object(session,'loaded',return_value=True), patch.object(session,'ctl') as ctl:
            self.assertFalse(session.rollback())
            detach.assert_called_once()
            ctl.assert_not_called()

    def test_portrait_dimensions(self):
        for portrait, size in [(True, (2, 3)), (False, (3, 2))]:
            data = scanout.png_from_bgra(bytes(24), 2, 3, portrait)
            self.assertEqual((int.from_bytes(data[16:20], 'big'), int.from_bytes(data[20:24], 'big')), size)

    def test_short_frame_rejected(self):
        with self.assertRaises(ValueError):
            scanout.packed_pixels(b'',1600)
        self.assertEqual(scanout.packed_pixels(b'abcd....efgh',8,1,2),b'abcdefgh')


if __name__=='__main__':
    unittest.main()
