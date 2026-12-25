"""Memory workload safety and sampling without an actual service."""

import unittest
from unittest.mock import patch

from memory_probe import request, workload


class MemoryProbeTest(unittest.TestCase):
    @patch("memory_probe.exchange")
    def test_lost_action_is_not_retried(self, exchange):
        exchange.side_effect = TimeoutError
        with self.assertRaises(TimeoutError):
            request("fixture", "actions/next", "POST")
        exchange.assert_called_once()

    @patch("memory_probe.time.sleep")
    @patch("memory_probe.exchange")
    def test_only_explicit_busy_conflicts_are_retried(self, exchange, sleep):
        exchange.side_effect = [
            (409, {"error": {"code": "busy"}}),
            (409, {"error": {"code": "instance_changed"}}),
        ]
        with self.assertRaisesRegex(RuntimeError, "409"):
            request("fixture", "actions/next", "POST")
        self.assertEqual(exchange.call_count, 2)
        sleep.assert_called_once()

    @patch("memory_probe.request")
    def test_running_service_is_left_alone(self, api):
        api.return_value = {"paused": False}
        with self.assertRaisesRegex(RuntimeError, "paused"):
            workload("fixture", {})
        api.assert_called_once_with("fixture", "status")
