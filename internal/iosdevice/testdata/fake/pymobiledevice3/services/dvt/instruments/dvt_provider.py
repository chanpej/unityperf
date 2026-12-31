import os


class InvalidServiceError(Exception):
    pass


class DvtProvider:
    def __init__(self, source):
        # Before iOS 17 the service is reached without a tunnel.
        assert (source == "rsd") == (int(os.environ.get("FAKE_IOS_VERSION", "26").split(".")[0]) >= 17)

    async def __aenter__(self):
        if os.environ.get("FAKE_IOS") == "no-image":
            raise InvalidServiceError()
        return self

    async def __aexit__(self, *_):
        pass
