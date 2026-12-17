import json
import os
from pathlib import Path
import tempfile
import threading
import unittest
from unittest.mock import patch
import manager_settings as settings


class Control:
    lock = threading.RLock()

    def status(self):
        return {'state': 'stopped'}


class SettingsTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.env = patch.dict(os.environ, LOCALAPPDATA=self.temp.name)
        self.env.start()
        self.control = Control()
        self.data = {'backend': 'polystrata', 'model': str(Path(self.temp.name) / 'model.gguf')}

    def tearDown(self):
        self.env.stop()
        self.temp.cleanup()

    def test_persists_zero_temperature_and_restores_after_reload(self):
        result = settings.save_settings(self.control, dict(self.data, values={'temperature': 0, 'top_k': 0}))
        self.assertEqual(result['values'], {'temperature': 0, 'top_k': 0})
        self.assertEqual(settings.get_settings(Control(), self.data)['values'], result['values'])
        self.assertFalse(result['live'])

    def test_reset_preserves_backend_reasoning_defaults(self):
        path = settings.settings_path(self.data['model'])
        path.parent.mkdir(parents=True)
        path.write_text(json.dumps({'temperature': 1, 'reasoning_effort': 'low', 'max_tokens': 1024}))
        settings.save_settings(self.control, dict(self.data, values={}))
        self.assertEqual(json.loads(path.read_text()), {'reasoning_effort': 'low', 'max_tokens': 1024})

    def test_profiles_are_per_model(self):
        settings.save_settings(self.control, dict(self.data, values={'temperature': 0.42}))
        other = dict(self.data, model=str(Path(self.temp.name) / 'another.gguf'))
        self.assertEqual(settings.get_settings(self.control, other)['values'], {})

    def test_rejects_unsupported_and_invalid_without_writing(self):
        for values in ({'min_p': .1}, {'seed': 0}, {'top_p': 0}, {'top_k': .5},
                       {'temperature': True}, {'temperature': float('nan')}, {'temperature': 3}):
            with self.subTest(values=values), self.assertRaises(ValueError):
                settings.save_settings(self.control, dict(self.data, values=values))
        self.assertFalse(settings.settings_path(self.data['model']).exists())

    def test_detects_inkling_dspark_and_clears_it_for_qwen(self):
        folder = Path(self.temp.name)
        inkling = folder / 'Inkling-2-Mini-GSQ-RCO-IQ3_S.gguf'
        dspark = folder / 'dspark-Inkling-2-Mini-Q8_0.gguf'
        qwen = folder / 'Qwen4-35B-A3B-GSQ-RCO-IQ3_XXS-00001-of-00002.gguf'
        for path in (inkling, dspark, qwen):
            path.touch()
        self.assertEqual(settings.find_draft({'model': str(inkling)})['path'], str(dspark))
        self.assertEqual(settings.find_draft({'model': str(qwen), 'current': str(dspark)})['path'], '')

    def test_detects_matching_dflash_ignores_other_sizes_and_projector(self):
        folder = Path(self.temp.name)
        model = folder / 'Qwen3.5-35B-A3B-Q4_K_M.gguf'
        matching = folder / 'DFlash2-Qwen3.5-35B-A3B-BF16.gguf'
        for path in (model, matching, folder / 'DFlash2-Qwen3.5-9B-BF16.gguf',
                     folder / 'mmproj-Qwen3.5-35B-A3B-BF16.gguf'):
            path.touch()
        result = settings.find_draft({'model': str(model)})
        self.assertEqual((result['path'], result['mode']), (str(matching), 'dflash2'))

    def test_no_draft_or_missing_model_clears_old_path(self):
        model = Path(self.temp.name) / 'Inkling-2-Mini-Q4.gguf'
        model.touch()
        self.assertEqual(settings.find_draft({'model': str(model), 'current': 'old.gguf'})['path'], '')
        model.unlink()
        self.assertEqual(settings.find_draft({'model': str(model)})['path'], '')


if __name__ == '__main__':
    unittest.main()
