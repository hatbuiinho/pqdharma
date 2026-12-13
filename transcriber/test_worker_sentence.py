"""Verify sentence edits reach alignment without publishing live audio early."""
import importlib
import os
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import MagicMock, patch


class WorkerSentenceTest(unittest.TestCase):
    def test_staged_audio_and_payload_reach_completion_for_both_languages(self):
        with patch.dict(os.environ, {'DATABASE_URL': 'unused'}):
            worker = importlib.import_module('worker')
        for language in ['en', 'vi']:
            with self.subTest(language=language), tempfile.TemporaryDirectory() as directory:
                path = Path(directory)/'replacement.mp3'
                path.write_bytes(b'audio')
                job = {'id': 'job', 'recording_id': 'recording', 'kind': 'edit',
                       'audio_file': 'original.mp3', 'language': language,
                       'payload': {'resynthesize': True, 'pdfTts': {'language': language},
                                   'text': 'New sentence.', 'startMs': 0, 'endMs': 2000}}
                db = MagicMock()
                storage = MagicMock();storage.client = None
                whisper = MagicMock()
                whisper.load_audio.return_value = [0]*32000
                whisper.align.return_value = {'segments': [{'words': [
                    {'word': 'New', 'start': 0, 'end': .8, 'score': .9},
                    {'word': 'sentence.', 'start': .9, 'end': 2, 'score': .9}]}]}
                source = {'segments': [{'start': 0, 'end': 2, 'text': 'New sentence.'}]}
                with patch.dict(sys.modules, {'torch': MagicMock(), 'whisperx': whisper, 'faster_whisper': MagicMock()}), \
                     patch.object(worker, 'Storage', return_value=storage), \
                     patch.object(worker, 'align_model', object()), patch.object(worker, 'vi_align_model', object()), \
                     patch('sentence_audio.prepare_sentence_audio', return_value=(path, source)), \
                     patch('sentence_audio.clean_sentence_cache') as clean:
                    worker.process(db, job)
                storage.publish.assert_not_called()
                statements = [call.args[0] for call in db.execute.call_args_list]
                self.assertFalse(any(sql.startswith('UPDATE recordings') for sql in statements))
                saved = next(call.args[1][0].obj for call in db.execute.call_args_list
                             if call.args[0].startswith('UPDATE processing_jobs SET payload='))
                self.assertEqual(saved['durationMs'], 2000)
                result = next(call.args[1][0].obj for call in db.execute.call_args_list
                              if call.args[0].startswith('UPDATE processing_jobs SET result='))
                self.assertEqual(result[0]['text'], 'New sentence.')
                self.assertEqual(result[0]['endMs'], 2000)
                self.assertEqual([t['text'] for t in result[0]['tokens']], ['New', 'sentence.'])
                clean.assert_called_once_with(path, 'job')


if __name__ == '__main__':
    unittest.main()
