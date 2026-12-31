import os


class DeviceInfo:
    def __init__(self, dvt):
        pass

    async def __aenter__(self):
        return self

    async def __aexit__(self, *_):
        pass

    async def proclist(self):
        front = os.environ.get("FAKE_IOS") != "background"
        return [
            {"pid": 1, "name": "launchd", "isApplication": False, "foregroundRunning": True},
            {"pid": 40, "name": "Other", "isApplication": True, "foregroundRunning": front},
            {"pid": 41, "name": "My Game", "bundleIdentifier": "com.example.game", "isApplication": True, "foregroundRunning": front},
        ]
