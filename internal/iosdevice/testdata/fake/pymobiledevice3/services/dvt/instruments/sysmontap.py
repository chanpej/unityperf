class Sysmontap:
    @classmethod
    async def create(cls, dvt):
        return cls()

    async def __aenter__(self):
        return self

    async def __aexit__(self, *_):
        pass

    async def iter_processes(self):
        yield [{"pid": 41, "physFootprint": None}]
        yield [{"pid": 40, "physFootprint": 1}, {"pid": 41, "physFootprint": 734003200}]
