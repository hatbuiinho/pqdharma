"""Private CPU Vietnamese synthesis; model downloads only, document text stays local."""
import io
import json
import logging
import math
import os
import subprocess
import threading
import unicodedata
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

VOICES = {'vi_thien_tam_duc': 'Thiền Tâm Đức', 'vi_thien_minh': 'Thiện Minh', 'vi_ngoc_huyen': 'Ngọc Huyền', 'vi_ngoc_linh': 'Ngọc Linh', 'vi_my_duyen': 'Mỹ Duyên', 'vi_duc_tri': 'Đức Trí', 'vi_mai_anh': 'Mai Anh', 'vi_hai_dang': 'Hải Đăng'}
model = None
lock = threading.Lock()
logging.basicConfig(level=logging.INFO)


def load_model():
    global model
    if model is None:
        from vieneu import Vieneu
        model = Vieneu(mode='v3turbo', backend='onnx', precision='fp32',
                       threads=int(os.environ.get('CPU_THREADS', '3')))
    return model


def synthesize(data):
    text, voice = data.get('text', '').strip(), data.get('voice')
    speed = float(data.get('speed', 1))
    if not text or len(text) > 4000 or voice not in VOICES or not math.isfinite(speed) or not .75 <= speed <= 1.25:
        raise ValueError('Invalid text, voice or speed')
    import soundfile as sf
    import numpy as np
    # OCR can produce turns containing only punctuation or decorative symbols.
    # The model normalizes these to no speech; retain a short pause instead.
    if not any(unicodedata.category(char)[0] in {'L', 'N'} for char in text):
        output = io.BytesIO()
        sf.write(output, np.zeros(12000, dtype=np.float32), 48000, format='WAV', subtype='PCM_16')
        return output.getvalue()
    with lock:
        engine = load_model()
        audio = engine.infer(text, voice=VOICES[voice])
        rate = engine.sample_rate
    if len(audio) == 0 or not np.isfinite(audio).all():
        raise RuntimeError('Invalid model output')
    output = io.BytesIO()
    sf.write(output, audio, rate, format='WAV', subtype='PCM_16')
    if speed == 1:
        return output.getvalue()
    encoded = subprocess.run(['ffmpeg', '-nostdin', '-v', 'error', '-i', 'pipe:0', '-af', f'atempo={speed}',
                           '-ac', '1', '-ar', str(rate), '-f', 'wav', 'pipe:1'],
                          input=output.getvalue(), capture_output=True, check=True, timeout=60).stdout
    samples, rate = sf.read(io.BytesIO(encoded), dtype='float32')
    output = io.BytesIO()
    sf.write(output, samples, rate, format='WAV', subtype='PCM_16')
    return output.getvalue()


class Handler(BaseHTTPRequestHandler):
    def send(self, status, data, mime='application/json'):
        self.send_response(status)
        self.send_header('Content-Type', mime)
        self.send_header('Content-Length', str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        if self.path == '/health':
            self.send(200, json.dumps({'ok': True, 'modelLoaded': model is not None}).encode())
        else:
            self.send(404, b'{}')

    def do_POST(self):
        if self.path != '/synthesize':
            self.send(404, b'{}')
            return
        try:
            size = int(self.headers.get('Content-Length', '0'))
            if not 0 < size <= 32000:
                raise ValueError('Invalid size')
            data = json.loads(self.rfile.read(size))
            audio = synthesize(data)
            self.send(200, audio, 'audio/wav')
        except (ValueError, TypeError, AttributeError):
            self.send(400, b'{"error":"Invalid synthesis request"}')
        except Exception:
            logging.exception('Vietnamese synthesis failed')
            self.send(503, b'{"error":"Vietnamese synthesis failed; retry after checking tts-vi logs"}')


if __name__ == '__main__':
    ThreadingHTTPServer(('0.0.0.0', 8000), Handler).serve_forever()
