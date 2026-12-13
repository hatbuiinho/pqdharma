import io
import unittest
import wave
from unittest.mock import patch

import numpy as np

import server


class SynthesisTests(unittest.TestCase):
    def test_ocr_symbols_are_a_pause_without_loading_model(self):
        with patch.object(server, 'load_model', side_effect=AssertionError('Model must not run')):
            for text in ('_—', '...', '★'):
                with self.subTest(text=text):
                    raw = server.synthesize({'text': text, 'voice': 'vi_hai_dang', 'speed': 1})
                    with wave.open(io.BytesIO(raw)) as audio:
                        self.assertEqual(audio.getparams()[:4], (1, 2, 48000, 12000))
                        self.assertEqual(audio.readframes(12000), bytes(24000))

    def test_all_voices_resolve_to_installed_presets(self):
        import json
        import pathlib
        import vieneu
        presets = json.loads((pathlib.Path(vieneu.__file__).parent / 'assets/voices_v3_turbo.json').read_text())['presets']
        with patch.object(server, 'load_model') as load:
            load.return_value.sample_rate = 48000
            load.return_value.infer.return_value = np.zeros(4800, dtype=np.float32)
            for voice_id, name in server.VOICES.items():
                with self.subTest(voice=voice_id):
                    self.assertIn(name, presets)
                    server.synthesize({'text': 'Nguyện một ngày an lành.', 'voice': voice_id, 'speed': 1})
                    load.return_value.infer.assert_called_with('Nguyện một ngày an lành.', voice=name)

    def test_vietnamese_and_numbers_still_use_model(self):
        with patch.object(server, 'load_model') as load:
            load.return_value.sample_rate = 48000
            load.return_value.infer.return_value = np.zeros(4800, dtype=np.float32)
            for text in ('Tâm bất thiện', '218'):
                server.synthesize({'text': text, 'voice': 'vi_hai_dang', 'speed': 1})
                load.return_value.infer.assert_called_with(text, voice='Hải Đăng')


if __name__ == '__main__':
    unittest.main()
