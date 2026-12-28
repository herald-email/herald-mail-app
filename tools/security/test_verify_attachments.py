import unittest

from verify_attachments import validate


class EvidenceTests(unittest.TestCase):
    def test_missing_skipped_failed_or_wrong_repetition_count(self):
        passed = {"Action": "pass", "Test": "TestWorker"}
        for events in ([], [passed], [passed] * 3,
                       [passed, passed, {"Action": "skip"}],
                       [passed, passed, {"Action": "fail"}]):
            with self.assertRaises(SystemExit):
                validate(events, ["TestWorker"], 2)
        validate([passed, passed], ["TestWorker"], 2)

    def test_missing_child(self):
        with self.assertRaises(SystemExit):
            validate([{"Action": "pass", "Test": "TestWorker"}],
                     ["TestWorker", "TestWorker/image"], 1)


if __name__ == "__main__":
    unittest.main()
