import io
import json
import math
import os
import shutil
import struct
import subprocess
import tempfile
import unittest
import wave
from pathlib import Path
from unittest.mock import patch

from sentence_audio import prepare_sentence_audio, splice_audio, stage_asset, silence_cut, replacement_bounds


class Progress:
    def report(self, *_):
        pass


def write_tone(path, seconds, frequency=440, rate=24000):
    with wave.open(str(path), 'wb') as out:
        out.setparams((1, 2, rate, 0, 'NONE', 'not compressed'))
        out.writeframes(b''.join(struct.pack('<h', round(4000*math.sin(2*math.pi*frequency*i/rate)))
                                 for i in range(round(seconds*rate))))


def duration(path):
    return float(subprocess.check_output(['ffprobe', '-v', 'error', '-show_entries',
                                         'format=duration', '-of', 'csv=p=0', str(path)]))


class SentenceAudioTest(unittest.TestCase):
    @unittest.skipUnless(shutil.which('ffmpeg'), 'requires FFmpeg')
    def test_splice_duration_and_edge_intervals(self):
        with tempfile.TemporaryDirectory() as directory:
            directory = Path(directory)
            original, replacement, result = [directory / name for name in ('original.wav', 'new.wav', 'result.mp3')]
            write_tone(original, 3)
            write_tone(replacement, .5, 660)
            for start, end in [(1000, 2000), (0, 1000), (2000, 3000), (0, 3000)]:
                with self.subTest(start=start, end=end):
                    splice_audio(original, replacement, result, start, end)
                    self.assertAlmostEqual(duration(result), 3-(end-start)/1000+.5, delta=.06)

    @unittest.skipUnless(shutil.which('ffmpeg'), 'requires FFmpeg')
    def test_only_selected_sentence_synthesized_retry_and_original_unchanged(self):
        with tempfile.TemporaryDirectory() as directory:
            directory = Path(directory)
            original = directory/'original.wav'
            write_tone(original, 3)
            original_bytes = original.read_bytes()
            voice = directory/'voice.wav'
            write_tone(voice, .5)
            spec = {'language': 'vi', 'speed': .9, 'gap': .5, 'voices': {'narrator': 'vi_hai_dang'},
                    'turns': [{'speaker': 'narrator', 'text': 'Một. Câu mới. Ba.'}]}
            job = {'id': 'test', 'payload': {'pdfTts': spec, 'speaker': 'narrator', 'replacementText': 'Câu mới.',
                   'replaceStartMs': 1000, 'replaceEndMs': 2000, 'startMs': 0, 'endMs': 3000,
                   'oldEndMs': 3000, 'text': 'Một. Câu mới. Ba.'}}
            requests = []
            def synthesize(req, **_):
                requests.append(json.loads(req.data))
                return io.BytesIO(voice.read_bytes())
            with patch('urllib.request.urlopen', side_effect=synthesize), patch('sentence_audio.replacement_bounds', return_value=(1000, 2000)):
                path, source = prepare_sentence_audio(original, job, Progress())
                again, source_again = prepare_sentence_audio(original, job, Progress())
            self.assertEqual(len(requests), 1)
            self.assertEqual(requests[0]['text'], 'Câu mới.')
            self.assertEqual(requests[0]['voice'], 'vi_hai_dang')
            self.assertEqual(requests[0]['speed'], .9)
            self.assertEqual(job['payload']['endMs'], 2500)
            self.assertEqual(source['segments'][0]['end'], 2.5)
            self.assertEqual((path, source), (again, source_again))
            self.assertEqual(original.read_bytes(), original_bytes)
            self.assertAlmostEqual(duration(path), 2.5, delta=.06)

    @unittest.skipUnless(shutil.which('ffmpeg'), 'requires FFmpeg')
    def test_boundary_consumes_residual_syllable_after_highlight(self):
        with tempfile.TemporaryDirectory() as directory:
            original = Path(directory)/'original.wav'
            # Old last word has a late syllable from 1.25 to 1.4 s, after the
            # highlight endpoint. Choose the final pause, not the earlier pause.
            rate = 24000
            frames = []
            for i in range(2*rate):
                t = i/rate
                active = t < 1.05 or 1.25 <= t < 1.4 or t >= 1.7
                frames.append(struct.pack('<h', round(4000*math.sin(2*math.pi*440*t)) if active else 0))
            with wave.open(str(original), 'wb') as out:
                out.setparams((1,2,rate,0,'NONE','not compressed'))
                out.writeframes(b''.join(frames))
            end = silence_cut(original, 1000, 1700, 'end')
            self.assertGreater(end, 1400)
            self.assertLess(end, 1700)
            self.assertAlmostEqual(end, 1550, delta=10)
            p = {'cutLeftMs':0,'cutRightMs':1700,'startsTurn':True,
                 'replaceEndMs':1000,'startMs':0,'oldEndMs':2000}
            self.assertEqual(replacement_bounds(original,p), (0,end))
            p['endsTurn'] = True
            self.assertEqual(replacement_bounds(original,p), (0,2000))

    @unittest.skipUnless(shutil.which('ffmpeg'), 'requires FFmpeg')
    def test_no_silence_refuses_unsafe_edit(self):
        with tempfile.TemporaryDirectory() as directory:
            original = Path(directory)/'original.wav'
            write_tone(original, 1)
            with self.assertRaisesRegex(ValueError, 'khoảng lặng'):
                silence_cut(original, 100, 900, 'end')

    def test_legacy_payload_refuses_unsafe_cut(self):
        with self.assertRaisesRegex(ValueError, 'Tác vụ cũ'):
            replacement_bounds('original', {'startMs': 0})

    def test_invalid_interval_does_not_run_encoder(self):
        with patch('subprocess.run') as run:
            with self.assertRaises(ValueError):
                splice_audio('original', 'new', 'output', 10, 10)
            run.assert_not_called()

    @unittest.skipUnless(os.environ.get('TEST_DATABASE_URL'), 'requires isolated PostgreSQL')
    def test_real_transaction_keeps_live_asset_pointer(self):
        import psycopg
        from psycopg.rows import dict_row
        class TestStorage:
            client = True
            def publish(self, db, *_):
                db.execute("UPDATE recording_assets SET object_key='new.mp3',sha256='new'")
        with psycopg.connect(os.environ['TEST_DATABASE_URL'], autocommit=True, row_factory=dict_row) as db:
            db.execute('CREATE TEMP TABLE recording_assets(recording_id text,kind text,object_key text,content_type text,size_bytes bigint,sha256 text)')
            db.execute("INSERT INTO recording_assets VALUES('r','audio','old.mp3','audio/mpeg',10,'old')")
            job = {'recording_id': 'r', 'payload': {}}
            stage_asset(db, TestStorage(), job, Path('new.mp3'))
            self.assertEqual(job['payload']['audioAsset']['object_key'], 'new.mp3')
            self.assertEqual(db.execute('SELECT object_key FROM recording_assets').fetchone()['object_key'], 'old.mp3')

    def test_asset_pointer_is_staged_in_rollback_transaction(self):
        from unittest.mock import MagicMock
        db, storage = MagicMock(), MagicMock()
        asset = {'object_key': 'immutable/new.mp3', 'content_type': 'audio/mpeg', 'size_bytes': 123, 'sha256': 'abc'}
        db.execute.return_value.fetchone.return_value = asset
        job = {'recording_id': 'r', 'payload': {}}
        stage_asset(db, storage, job, Path('new.mp3'))
        db.transaction.assert_called_once_with(force_rollback=True)
        self.assertEqual(job['payload']['audioAsset'], asset)


if __name__ == '__main__':
    unittest.main()
