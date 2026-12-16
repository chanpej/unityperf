"""Transport contract tests using the installed pymobiledevice3 models and fake USB I/O."""
import datetime
import io
import json
import unittest
from contextlib import redirect_stdout
from types import SimpleNamespace
from unittest.mock import AsyncMock, patch

from pymobiledevice3.services.os_trace import SyslogEntry, SyslogLabel, SyslogLogLevel
import worker


class WorkerTests(unittest.IsolatedAsyncioTestCase):
    def test_console(self):
        sample = SyslogEntry(pid=42, timestamp=datetime.datetime(2026, 1, 1, 10, 1, 2, 123000),
                             level=SyslogLogLevel.ERROR, image_name="/a/UnityFramework", image_offset=0,
                             filename="/Games/Test.app/Test", message="中文\nline 2", label=SyslogLabel("a", "b"))
        with redirect_stdout(io.StringIO()) as lines:
            worker.emit(row=worker.entry(sample))
        self.assertEqual(len(lines.getvalue().splitlines()), 1)
        self.assertEqual(json.loads(lines.getvalue())["row"], dict(
            time="10:01:02.123", pid=42, level="ERROR", image="UnityFramework",
            process="Test", category="b / a", message="中文\nline 2"))

    async def test_wrong_device(self):
        with patch("pymobiledevice3.usbmux.list_devices", new=AsyncMock(return_value=[
                SimpleNamespace(connection_type="USB", serial="B")])):
            with self.assertRaisesRegex(worker.UserError, "已更换"):
                async with worker.phone("A"):
                    self.fail("wrong device opened")

    async def test_reports(self):
        data = b"test\x00\r\n" * 360000
        with patch("pymobiledevice3.services.afc.AfcService") as service:
            afc = service.return_value.__aenter__.return_value
            afc.listdir.side_effect = [["Retired", "ignore.zip", "Game.ips"], ["old.crash"]]
            with redirect_stdout(io.StringIO()) as result:
                await worker.reports(None, "test", "list", "")
            self.assertEqual(json.loads(result.getvalue())["names"], ["Game.ips", "Retired/old.crash"])
            afc.stat.return_value = {"st_ifmt": "S_IFREG", "st_size": len(data)}
            for mode in ["preview", "copy"]:
                src = io.BytesIO(data)
                afc.fread.side_effect = lambda handle, size: src.read(size)
                output = io.BytesIO()
                stream = io.TextIOWrapper(output, encoding="utf-8", newline="\n")
                with redirect_stdout(stream):
                    await worker.reports(None, "test", mode, "Game.ips")
                info, payload = output.getvalue().split(b"\n", 1)
                self.assertEqual(json.loads(info)["size"], len(data))
                self.assertEqual(payload, data if mode == "copy" else data[:2097152])
            self.assertEqual(afc.fclose.await_count, 2)
            afc.rm.assert_not_called()

if __name__ == "__main__":
    unittest.main()
