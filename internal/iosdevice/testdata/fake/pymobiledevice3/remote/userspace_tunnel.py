class TunnelProvider:
    def __init__(self, proxy, client):
        pass


class UserspaceRsdTunnel:
    def __init__(self, provider_factory):
        self.provider_factory = provider_factory

    async def __aenter__(self):
        await self.provider_factory()
        return "rsd"

    async def __aexit__(self, *_):
        pass
