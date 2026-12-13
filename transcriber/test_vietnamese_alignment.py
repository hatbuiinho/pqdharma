import importlib.util
import unittest
from types import SimpleNamespace

from vietnamese_alignment import align_vietnamese, original_words, WindowedCTCModel


class Progress:
    def report(self, *_):
        pass


class VietnameseAlignmentTest(unittest.TestCase):
    def test_source_words_and_diacritics_are_preserved(self):
        text = 'Nam mô Phật. 2026 an la\u0300nh.'
        aligned = [{'word': word, 'start': i, 'end': i + .5, 'score': .9}
                   for i, word in enumerate(['Nam', 'mô', 'Phật.', 'an', 'lành.'])]
        words = original_words(text, aligned)
        self.assertEqual([word['word'] for word in words], text.split())
        self.assertTrue(words[3]['estimated'])
        self.assertFalse(words[4]['estimated'])
        self.assertFalse(words[5]['estimated'])

    def test_paragraphs_and_gaps_remain_unchanged_with_word_timing(self):
        turns = [{'text': 'Nam mô Phật.', 'start': 0, 'end': 3},
                 {'text': 'An lành.', 'start': 4, 'end': 6}]
        def align(segments, *_args, **_kwargs):
            turn = segments[0]
            words = [{'word': word, 'start': turn['start'] + i,
                      'end': turn['start'] + i + .5, 'score': .9}
                     for i, word in enumerate(turn['text'].split())]
            return {'segments': [{'words': words}]}
        result = align_vietnamese(turns, None, None, None, Progress(), align)
        self.assertEqual([segment['text'] for segment in result], [turn['text'] for turn in turns])
        self.assertEqual([len(segment['tokens']) for segment in result], [3, 2])
        self.assertEqual(result[1]['startMs'], 4000)
        self.assertEqual(result[0]['tokens'][1]['startMs'], 1000)
        self.assertFalse(any(token['endEstimated'] for segment in result for token in segment['tokens']))

    def test_failed_word_matches_are_split_and_marked_estimated(self):
        def align(*_args, **_kwargs):
            return {'segments': [{'words': []}]}
        result = align_vietnamese([{'text': 'Nam mô Phật.', 'start': 1, 'end': 4}],
                                 None, None, None, Progress(), align)
        tokens = result[0]['tokens']
        self.assertEqual([token['text'] for token in tokens], ['Nam', 'mô', 'Phật.'])
        self.assertTrue(all(token['endEstimated'] for token in tokens))


@unittest.skipUnless(importlib.util.find_spec('torch'), 'torch only installed in speech container')
class WindowedCTCTest(unittest.TestCase):
    def test_context_windows_preserve_all_frames_and_bound_model_input(self):
        import torch
        calls = []
        class Model:
            config = SimpleNamespace(conv_stride=[2])
            def __call__(self, waveform):
                calls.append(waveform.shape[-1])
                # Simulate CTC's finite convolution receptive field.
                return SimpleNamespace(logits=waveform[..., :-2:2].unsqueeze(-1))
        audio = torch.arange(103, dtype=torch.float32).unsqueeze(0)
        model = Model()
        expected = model(audio).logits
        calls.clear()
        actual = WindowedCTCModel(model, sample_rate=10, seconds=2, context_seconds=1)(audio).logits
        self.assertTrue(torch.equal(expected, actual))
        self.assertLessEqual(max(calls), 40)
        self.assertGreater(len(calls), 1)


if __name__ == '__main__':
    unittest.main()
