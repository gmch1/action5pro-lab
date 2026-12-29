import unittest
from unittest.mock import patch, Mock
import camera_state as camera


class ClipTests(unittest.TestCase):
    def test_reject_invalid_or_busy(self):
        lib=Mock()
        with patch.object(camera, 'getter', return_value=1),patch.object(camera,'state',return_value=(1,0)):
            for seconds in [5,3600]:
                with self.assertRaises(RuntimeError):
                    camera.timed_clip((lib,1),seconds,lambda:True,stopped=lambda _:False)
        lib.camera_start_recording.assert_not_called()
        lib.camera_stop_recording.assert_not_called()

    def test_early_stop_and_physical_shutter(self):
        for physical in (True,False):
            lib=Mock()
            lib.camera_start_recording.return_value=lib.camera_stop_recording.return_value=0
            states=[(3,0),(1,0),(3,0)] if physical else [(3,0),(1,0),(1,0),(1,0),(3,0)]
            with patch.object(camera,'getter',return_value=1),patch.object(camera,'state',side_effect=states):
                camera.timed_clip((lib,1),5,lambda:True,stopped=lambda wait: wait>0)
            lib.camera_start_recording.assert_called_once()
            self.assertEqual(lib.camera_stop_recording.call_count,int(not physical))
