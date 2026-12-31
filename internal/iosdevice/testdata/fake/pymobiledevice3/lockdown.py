"""Imitates the parts of pymobiledevice3 that worker.py uses. FAKE_IOS selects a behaviour."""
import os


class PairingDialogResponsePendingError(Exception):
    pass


class Client:
    paired = True
    product_version = os.environ.get("FAKE_IOS_VERSION", "26.0.1")

    async def close(self):
        pass


async def create_using_usbmux(serial=None, connection_type=None, autopair=True, pair_record=None, pair_timeout=None):
    if serial != os.environ.get("FAKE_IOS_SERIAL", "UDID") or connection_type != "USB":
        raise ValueError("wrong device")
    if os.environ.get("FAKE_IOS") == "locked":
        raise PairingDialogResponsePendingError()
    return Client()
