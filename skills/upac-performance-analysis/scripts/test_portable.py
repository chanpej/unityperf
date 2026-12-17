"""Run the shipped binary outside the repo against the recorded PD3U fixture."""
import json
import os
from pathlib import Path
import shutil
import struct
import subprocess
import tempfile
import unittest

from frame_stats import summarize


@unittest.skipUnless(os.name == 'nt', 'Windows x64 package')
class PortableTests(unittest.TestCase):
    def test_relocated_tool(self):
        skill = Path(__file__).resolve().parents[1]
        fixture = skill.parents[1] / 'test/same-session.uppc'
        with tempfile.TemporaryDirectory() as tmp:
            package = Path(tmp) / 'Offline Skill'
            shutil.copytree(str(skill), str(package))
            capture = Path(tmp) / 'example.upac'
            with fixture.open('rb') as source, capture.open('wb') as out:
                self.assertEqual(source.read(8), b'UPPC\x01\x00\x00\x00')
                out.write(bytes(20) + b'{}')
                count = 0
                while True:
                    prefix = source.read(4)
                    if not prefix:
                        break
                    size, = struct.unpack('<I', prefix)
                    chunk = source.read(size)
                    self.assertEqual(len(chunk), size)
                    out.write(prefix + chunk)
                    count += 1
                out.seek(0)
                out.write(struct.pack('<4sHHHHII', b'UPAC', 2, 0, 0, 0, count, 2))

            def run(*flags):
                cmd = [str(package / 'tools/upac.exe'), '-file', str(capture)] + list(flags)
                return subprocess.check_output(cmd, cwd=tmp, env=dict(os.environ, PATH=''))

            self.assertIsNone(json.loads(run('-metadata'))['phone'])
            phone = dict(model='SM-G9650', android='10', sdk='29', screen='1440x2960')
            metadata = json.dumps(dict(phone=phone, unityVersion='2022.3.47f1')).encode()
            with capture.open('rb') as raw:
                raw.seek(22)
                chunks = raw.read()
            with capture.open('wb') as out:
                out.write(struct.pack('<4sHHHHII', b'UPAC', 2, 0, 0, 0, count, len(metadata)))
                out.write(metadata)
                out.write(chunks)
            self.assertEqual(json.loads(run('-metadata'))['phone']['model'], phone['model'])
            summary = run().splitlines()
            self.assertEqual(json.loads(summary[0])['phone']['screen'], phone['screen'])
            expected = summarize(summary, 60)
            self.assertGreater(sum(group['valid'] for group in expected), 0)
            self.assertEqual(json.loads(run('-stats', '-fps', '60')), expected)
            peak = expected[0]['max']
            detail = ['-start', str(peak['position']), '-count', '1', '-image']
            row = json.loads(run(*detail).splitlines()[1])
            self.assertEqual(row['frameIndex'], peak['frameIndex'])
            self.assertTrue(row['threads'])
            self.assertNotIn('screenJpegBase64', row)
            # Attach a synthetic image payload to the real slow frame to verify alignment and byte preservation.
            epoch = row['clockEpoch']
            track = dict(Offsets={str(epoch): 0}, Shots=[dict(Epoch=epoch,
                         TimeNS=int(row['playerEndNs'])+2000000, JPEG='/9j/2Q==')])
            payload = json.dumps(track).encode()
            with capture.open('r+b') as out:
                out.seek(6)
                out.write(struct.pack('<H', 1))
                out.seek(0, 2)
                out.write(struct.pack('<I', len(payload)) + payload)
            row = json.loads(run(*detail).splitlines()[1])
            self.assertEqual((row['screenJpegBase64'], row['screenDeltaMs']), ('/9j/2Q==', 2))

            # The same real PD3U stream, now with the v5 battery track.
            energy = json.dumps({"Samples": [dict(source="android-battery", timeNS=1,
                                 values=[3.0, 750.0, 4.0, None, None])]}).encode()
            with capture.open('r+b') as out:
                out.seek(4)
                out.write(struct.pack('<HH', 5, 9))
                out.seek(0, 2)
                out.write(struct.pack('<I', len(energy)) + energy)
            self.assertEqual(json.loads(run('-metadata'))['energySamples'], 1)
            self.assertGreater(json.loads(run('-stats'))[0]['valid'], 0)

    def test_log_only_v6(self):
        tool = Path(__file__).resolve().parents[1] / 'tools/upac.exe'
        rows = [dict(id=1, level='Warning', text='启动', history=True, receivedAt=123),
                dict(id=2, level='Exception', text='切换\nPlayer.Load()', lastFrameIndex='151', clockEpoch=1, receivedAt=125)]
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / 'logs.upac'
            with path.open('wb') as stream:
                stream.write(struct.pack('<4sHHHHII', b'UPAC', 6, 16, 0, 0, 0, 2) + b'{}')
                stream.write(struct.pack('<IQ', len(rows), 3))
                for row in rows:
                    body = json.dumps(row).encode()
                    stream.write(struct.pack('<I', len(body)) + body)
            cmd = [str(tool), '-file', str(path)]
            meta = json.loads(subprocess.check_output(cmd + ['-metadata']))
            self.assertEqual((meta['logCount'], meta['logsDropped']), (2, 3))
            self.assertNotIn('text', str(meta))
            self.assertEqual([json.loads(line) for line in subprocess.check_output(cmd + ['-logs']).splitlines()], rows)
            self.assertEqual(json.loads(subprocess.check_output(cmd + ['-logs', '-start', '1', '-count', '1'])), rows[1])

    def test_memory_only_metadata(self):
        tool = Path(__file__).resolve().parents[1] / 'tools/upac.exe'
        snapshot = dict(source='snap', time=1000, target='baseline', rows=[dict(name='Texture2D', bytes=1048576, count=2)])
        pss = dict(source='pss', time=2000, target='game PID 42', rows=[dict(name='Graphics', bytes=3145728, count=0)])
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / 'memory.upac'
            with path.open('wb') as stream:
                stream.write(struct.pack('<4sHHHHII', b'UPAC', 3, 2, 0, 0, 0, 2) + b'{}')
                stream.write(struct.pack('<I', 2))
                for entry, payload in [(snapshot, b'snapshot-payload'), (pss, b'')]:
                    header = json.dumps(entry).encode()
                    stream.write(struct.pack('<IQ', len(header), len(payload)) + header + payload)
            meta = json.loads(subprocess.check_output([str(tool), '-file', str(path), '-metadata']))
            self.assertEqual(meta['rawChunks'], 0)
            self.assertEqual(meta['memory'], [snapshot, pss])
