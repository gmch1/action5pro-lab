import ctypes as c
import unittest
import power


class Fake:
    def __init__(self, level=0, fail=False):
        self.calls=[]
        self.level=level
        self.fail=fail

    def sysmode_create_lpc_client_handle(self, pointer, host):
        c.cast(pointer,c.POINTER(c.c_void_p))[0]=1
        return 0

    def sysmode_get_system_power_level(self, handle, pointer):
        c.cast(pointer,c.POINTER(c.c_int))[0]=self.level
        return 0

    def sysmode_acquire_wakelock(self, handle, kind, timeout, name):
        self.calls.append(('acquire',kind,timeout))
        return int(self.fail and len(self.calls)>1)

    def sysmode_release_wakelock(self, handle, kind, name):
        self.calls.append('release')
        return 0

    def sysmode_destroy_lpc_client_handle(self, handle):
        self.calls.append('destroy')


class LeaseTests(unittest.TestCase):
    def test_single_renewal(self):
        fake=Fake()
        ready=[]
        reads=iter([[],[1]])
        power.serve(fake,1,ready.append,lambda *_:(next(reads),[],[]), idle=lambda:True, clock=iter([0,5]).__next__)
        self.assertEqual(ready,['READY','IDLE'])
        self.assertEqual(fake.calls,[('acquire',2,15000)]*2+['release','destroy'])

    def test_no_lock_on_suspended_system(self):
        fake=Fake(2)
        with self.assertRaises(RuntimeError):
            power.serve(fake,1,self.fail,idle=lambda:True)
        self.assertEqual(fake.calls,['destroy'])

    def test_lost_lease_cleans_up(self):
        fake=Fake(fail=True)
        with self.assertRaises(RuntimeError):
            power.serve(fake,1,lambda _:None,lambda *_:([],[],[]),idle=lambda:True,clock=iter([0,5]).__next__)
        self.assertEqual(fake.calls[-2:],['release','destroy'])


    def test_recording_blocks_start(self):
        fake=Fake()
        events=[]
        power.serve(fake,1,events.append,idle=lambda:False)
        self.assertEqual(events,['BUSY'])
        self.assertFalse(fake.calls)

    def test_camera_preempts_before_next_renewal(self):
        fake=Fake()
        events=[]
        samples=iter([True,True,True,False])
        power.serve(fake,1,events.append,lambda *_:([],[],[]),idle=samples.__next__)
        self.assertEqual(events,['READY','IDLE','BUSY'])
        self.assertEqual(fake.calls,[('acquire',2,15000),'release','destroy'])

    def test_status_read_failure_releases(self):
        fake=Fake()
        with self.assertRaises(StopIteration):
            power.serve(fake,1,lambda _:None,lambda *_:([],[],[]),idle=iter([True,True]).__next__)
        self.assertEqual(fake.calls[-2:],['release','destroy'])
