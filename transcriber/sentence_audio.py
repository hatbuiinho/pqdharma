"""Stage a sentence replacement without touching the playable recording.

Only the selected interval is synthesized. FFmpeg decodes/joins the surrounding
original audio once; its timing remains unchanged apart from the new duration.
"""
import subprocess
import re
from pathlib import Path

from pdf_tts import prepare_pdf_audio


def splice_audio(original, replacement, destination, start_ms, end_ms):
    if start_ms < 0 or end_ms <= start_ms:
        raise ValueError('Khoảng audio thay thế không hợp lệ')
    # A common sample rate avoids timestamp drift between TTS engines and MP3.
    graph = (
        f'[0:a]aresample=48000,asplit=2[head][tail];'
        f'[head]atrim=end={start_ms/1000:.3f},asetpts=PTS-STARTPTS[a];'
        f'[1:a]aresample=48000,asetpts=PTS-STARTPTS[b];'
        f'[tail]atrim=start={end_ms/1000:.3f},asetpts=PTS-STARTPTS[c];'
        '[a][b][c]concat=n=3:v=0:a=1[out]')
    subprocess.run(['ffmpeg', '-nostdin', '-y', '-v', 'error', '-i', str(original),
                    '-i', str(replacement), '-filter_complex', graph, '-map', '[out]',
                    '-codec:a', 'libmp3lame', '-b:a', '192k', str(destination)],
                   check=True, timeout=300)


def silence_cut(path, left_ms, right_ms, edge):
    """Cut at the outermost real pause, consuming unaligned word tails.

    Use a strict threshold and at least 60 ms of quiet. Never fall back to a
    highlight timestamp: that can retain a syllable or truncate the next word.
    """
    if right_ms-left_ms < 60:
        raise ValueError('Không có khoảng nghỉ an toàn để ghép câu; hãy chọn cả đoạn.')
    output = subprocess.run(
        ['ffmpeg', '-nostdin', '-hide_banner', '-v', 'info', '-ss', f'{left_ms/1000:.3f}',
         '-i', str(path), '-t', f'{(right_ms-left_ms)/1000:.3f}',
         '-af', 'silencedetect=noise=-40dB:d=0.06', '-f', 'null', '-'],
        capture_output=True, text=True, check=True, timeout=30)
    intervals, start = [], None
    for kind, value in re.findall(r'silence_(start|end): ([0-9.]+)', output.stderr):
        value = max(0, min(right_ms-left_ms, float(value)*1000))
        if kind == 'start':
            start = value
        elif start is not None:
            if value-start >= 60:
                intervals.append((start, value))
            start = None
    if start is not None and right_ms-left_ms-start >= 60:
        intervals.append((start, right_ms-left_ms))
    if not intervals:
        raise ValueError('Không tìm thấy khoảng lặng an toàn để ghép câu; hãy chọn cả đoạn.')
    a, b = intervals[0 if edge == 'start' else -1]
    return round(left_ms+(a+b)/2)


def replacement_bounds(original, p):
    # Payloads queued by older APIs lack gap context. Refuse unsafe word cuts.
    if 'cutLeftMs' not in p or 'cutRightMs' not in p:
        raise ValueError('Tác vụ cũ thiếu mốc khoảng nghỉ; hãy mở lại và tạo lại câu.')
    start = p['startMs'] if p.get('startsTurn') else silence_cut(
        original, p['cutLeftMs'], p['replaceStartMs'], 'start')
    end = p['oldEndMs'] if p.get('endsTurn') else silence_cut(
        original, p['replaceEndMs'], p['cutRightMs'], 'end')
    return start, end


def prepare_sentence_audio(original, job, progress):
    p = job['payload']
    spec = p['pdfTts']
    start, end = replacement_bounds(original, p)
    # Unique, immutable filenames keep retries and the current player independent.
    staged = original.parent / (job['id'] + '-replacement.mp3')
    sentence = original.parent / (job['id'] + '-sentence.mp3')
    single = {**spec, 'turns': [{'speaker': p['speaker'], 'text': p['replacementText']}],
              'gap': 0, 'reviewedText': ''}
    source = prepare_pdf_audio(sentence, single, progress)
    new_duration = round(source['segments'][0]['end'] * 1000)
    delta = new_duration - (end - start)
    splice_audio(original, sentence, staged, start, end)
    p['audioCutStartMs'], p['audioCutEndMs'] = start, end
    if staged.stat().st_size > 200_000_000:
        raise ValueError('Audio vượt quá 200 MB')
    p['endMs'] = p['oldEndMs'] + delta
    p['audioFile'] = staged.name
    # Align the containing turn against its updated interval. Adjacent turns
    # retain their tokens and only move by delta when the API commits the result.
    return staged, {'segments': [{'start': p['startMs']/1000,
                                 'end': p['endMs']/1000, 'text': p['text']}]}


def stage_asset(db, storage, job, path):
    """Upload immutable bytes, but defer changing the live asset until Go commits."""
    if not storage.client:
        return
    # Storage.publish verifies uploaded content. Roll back its pointer update;
    # the object stays available for the final atomic transcript transaction.
    with db.transaction(force_rollback=True):
        storage.publish(db, job['recording_id'], 'audio', path, 'audio/mpeg', '.mp3')
        row = db.execute("SELECT object_key,content_type,size_bytes,sha256 FROM recording_assets WHERE recording_id=%s AND kind='audio'",
                         (job['recording_id'],)).fetchone()
        job['payload']['audioAsset'] = dict(row)


def clean_sentence_cache(path, job_id):
    from pdf_tts import clean_pdf_cache
    sentence = path.parent / (job_id + '-sentence.mp3')
    clean_pdf_cache(sentence)
    sentence.unlink(missing_ok=True)
    sentence.with_suffix('.source.json').unlink(missing_ok=True)
