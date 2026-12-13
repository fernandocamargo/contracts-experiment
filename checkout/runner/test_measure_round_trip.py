import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

from test_measures import RUNNER, score, tool, write_events


class MeasureRoundTripTest(unittest.TestCase):
    def test_real_generator_diagnostics_round_trip_through_transcripts(self):
        root = RUNNER.parents[1]
        validate = 'func Validate(input Input) error {\n\treturn nil\n}'
        input_type = 'type Input struct {\n\tProductID string `json:"-" path:"id"`\n}'
        cases = [
            ('unbroken-nine-examples', 'show-product', 'contracts.go', None, None, '', 0),
            ('missing-type', 'show-product', 'contracts.go',
             'type Output struct {', 'type Answer struct {', 'type Output is missing.', 1),
            ('type-named-like-contract', 'show-product', 'contracts.go',
             validate, 'type Validate struct{}', 'type Validate has the name of the contract Validate.', 1),
            ('missing-contract', 'show-product', 'contracts.go',
             'func Validate(', 'func ValidateInput(', 'Validate is missing.', 1),
            ('wrong-signature', 'show-product', 'contracts.go',
             'func Validate(input Input)', 'func Validate(input *Input)', 'Validate has the wrong signature.', 1),
            ('input-not-struct', 'show-product', 'contracts.go',
             input_type, 'type Input string', 'Input must be a struct', 1),
            ('binding-type', 'show-product', 'contracts.go',
             'ProductID string `json:"-" path:"id"`', 'ProductID bool `json:"-" path:"id"`',
             'Input.ProductID: a path or query parameter must be a string, an int or an int64', 1),
            ('binding-route-parameter', 'show-product', 'contracts.go',
             'path:"id"', 'path:"other"', 'Input.ProductID: "other" is not a parameter of the route', 1),
            ('feature-setting', 'payment-events', 'feature.json',
             '"kind": "consumer"', '"kind": "invented"',
             'kind must be http, saga, consumer or projection, not "invented"', 1),
            ('unknown-field', 'show-product', 'feature.json',
             '"optional": true', '"optional": true, "retries": 3', 'json: unknown field "retries"', 1),
            ('field-type-decoding', 'capture-payment', 'feature.json',
             '"status": 201', '"status": "created"',
             'json: cannot unmarshal string into Go struct field Feature.status of type int', 1),
            ('duplicate-route', 'show-product', 'feature.json',
             'GET /products/{id}', 'GET /customers/{id}/orders',
             'list-customer-orders already answers GET /customers/{id}/orders', 1),
            ('duplicate-topic', 'payment-events', 'feature.json',
             'provider.events', 'order.events', 'customer-orders already consumes order.events', 1),
            ('body-type-error', 'show-product', 'contracts.go',
             validate, validate.replace('return nil', 'return "body-type-error"'), '', 0),
        ]
        env = {**os.environ, 'GOPROXY': 'off', 'GOSUMDB': 'off', 'GOTOOLCHAIN': 'local', 'GOWORK': 'off'}
        for name, feature, filename, before, after, diagnostic, expected in cases:
            with self.subTest(case=name), tempfile.TemporaryDirectory(prefix='measure-round-trip-') as temporary:
                run = Path(temporary)
                shutil.copy2(root / 'go.mod', run / 'go.mod')
                way_b = run / 'checkout/arms/b'
                shutil.copytree(root / 'checkout/arms/b', way_b)
                shutil.copytree(root / 'checkout/platform', run / 'checkout/platform')
                features = way_b / 'features'
                self.assertEqual(len(list(features.glob('*/feature.json'))), 9)
                # Remove checked-in output so the success controls prove generation happened.
                for generated in way_b.rglob('zz_generated.go'):
                    generated.unlink()
                if before is not None:
                    path = features / feature / filename
                    source = path.read_text(encoding='utf-8')
                    self.assertEqual(source.count(before), 1, str(path))
                    path.write_text(source.replace(before, after, 1), encoding='utf-8')

                command = 'go generate ./features'
                generated = subprocess.run(['go', 'generate', './features'], cwd=way_b, env=env,
                                           stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                                           text=True, timeout=120)
                output = generated.stdout
                self.assertEqual(generated.returncode, 1 if expected else 0, output)
                if diagnostic:
                    self.assertIn(diagnostic, output)
                if not expected:
                    self.assertEqual(len(list(features.glob('*/zz_generated.go'))), 9)
                    self.assertTrue((way_b / 'service/zz_generated.go').is_file())
                if name == 'body-type-error':
                    built = subprocess.run(['go', 'build', './...'], cwd=way_b, env=env,
                                           stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                                           text=True, timeout=120)
                    self.assertEqual(built.returncode, 1, built.stdout)
                    self.assertIn('cannot use "body-type-error"', built.stdout)
                    command += ' && go build ./...'
                    output += built.stdout

                write_events(run, [tool(command, output)])
                for arm in ('b', 'bp'):
                    self.assertEqual(score.measures(run, arm)['training_gap'],
                                     {'counts': [expected], 'slope': None, 'first': expected,
                                      'last': expected, 'truncated': False}, output)
                if name == 'missing-type':
                    command += '; go generate ./features'
                    repeated = subprocess.run(['sh', '-c', command], cwd=way_b, env=env,
                                              stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                                              text=True, timeout=120)
                    self.assertEqual(repeated.returncode, 1, repeated.stdout)
                    self.assertEqual(repeated.stdout.count('type Output is missing.'), 2, repeated.stdout)
                    write_events(run, [tool(command, repeated.stdout)])
                    for arm in ('b', 'bp'):
                        self.assertEqual(score.measures(run, arm)['training_gap'],
                                         {'counts': [1, 1], 'slope': 0, 'first': 1,
                                          'last': 1, 'truncated': False}, repeated.stdout)


if __name__ == '__main__':
    unittest.main()
