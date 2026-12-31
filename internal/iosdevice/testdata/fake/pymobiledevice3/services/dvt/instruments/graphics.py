import asyncio


class Graphics:
    def __init__(self, dvt):
        pass

    async def __aenter__(self):
        return self

    async def __aexit__(self, *_):
        pass

    async def __aiter__(self):
        yield ["not a sample"]
        load = 0
        while True:
            yield {"Device Utilization %": load, "Renderer Utilization %": load - 1, "Tiler Utilization %": 7,
                   "In use system memory": 123456789, "CoreAnimationFramesPerSecond": 30, "Name": "A13", "Recovering": False}
            load += 40
            await asyncio.sleep(0.05)
