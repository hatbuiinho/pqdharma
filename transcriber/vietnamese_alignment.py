"""Vietnamese acoustic word timing, retaining paragraph and source-text boundaries."""
from difflib import SequenceMatcher
from types import SimpleNamespace
import unicodedata

from normalization import normalize_segments


class WindowedCTCModel:
    """Bound wav2vec inference memory without splitting text or inserting pauses."""
    def __init__(self, model, sample_rate=16000, seconds=8, context_seconds=1):
        self.model = model
        self.stride = 1
        for stride in model.config.conv_stride:
            self.stride *= stride
        self.window = max(self.stride, int(seconds * sample_rate) // self.stride * self.stride)
        self.context = int(context_seconds * sample_rate) // self.stride * self.stride

    def __call__(self, waveform):
        import torch
        size = waveform.shape[-1]
        if size <= self.window:
            return self.model(waveform)
        logits = []
        for start in range(0, size, self.window):
            end = min(start + self.window, size)
            left, right = max(0, start - self.context), min(size, end + self.context)
            output = self.model(waveform[..., left:right]).logits
            first = (start - left) // self.stride
            last = (end - left) // self.stride if end < size else output.shape[1]
            logits.append(output[:, first:last])
        return SimpleNamespace(logits=torch.cat(logits, dim=1))


def original_words(text, aligned_words):
    """Keep every source word, including numbers unrecognized by the CTC model."""
    words = text.split()
    def key(word):
        return unicodedata.normalize('NFC', word).casefold()
    result = [{'word': word, 'estimated': True} for word in words]
    matcher = SequenceMatcher(None, [key(word) for word in words],
                              [key(word.get('word', '')) for word in aligned_words], autojunk=False)
    for block in matcher.get_matching_blocks():
        for offset in range(block.size):
            index = block.a + offset
            aligned = aligned_words[block.b + offset]
            result[index] = {**aligned, 'word': words[index], 'estimated': aligned.get('score') is None}
    return result


def align_vietnamese(transcript, audio, model, metadata, progress, align):
    result = []
    for index, turn in enumerate(transcript):
        normalized = {**turn, 'text': unicodedata.normalize('NFC', turn['text'])}
        aligned = align([normalized], model, metadata, audio, 'cpu',
                        return_char_alignments=False, interpolate_method='ignore')
        words = [word for segment in aligned['segments'] for word in segment.get('words', [])]
        result.append({**turn, 'words': original_words(turn['text'], words)})
        progress.report(70 + 20 * (index + 1) / len(transcript),
                        f'Đã căn từng chữ tiếng Việt · đoạn {index+1}/{len(transcript)}')
    return normalize_segments(result)
