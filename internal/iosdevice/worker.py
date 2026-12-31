"""Screen, GPU and memory of one iPhone over USB, using Apple's Instruments services.

Usage: worker.py SERIAL screen|gpu|memory [NAME]
stdout carries one JSON object per line. A screenshot's line is followed by "size" raw bytes.
"""
import asyncio
import json
import sys
import time


class UserError(Exception):
    pass


def emit(data=b"", **fields):
    sys.stdout.buffer.write(json.dumps(fields, allow_nan=False).encode() + b"\n" + data)
    sys.stdout.buffer.flush()


async def paired(serial):
    from pymobiledevice3.lockdown import create_using_usbmux
    from pymobiledevice3.pair_records import create_pairing_records_cache_folder, get_local_pairing_record

    # A valid local pairing can coexist with an expired Apple Devices record.
    cached = get_local_pairing_record(serial, create_pairing_records_cache_folder())
    client = await create_using_usbmux(serial=serial, connection_type="USB", autopair=False, pair_record=cached)
    if not client.paired:
        await client.close()
        client = await create_using_usbmux(serial=serial, connection_type="USB", pair_timeout=15)
    return client


async def run(serial, work):
    from pymobiledevice3.services.dvt.instruments.dvt_provider import DvtProvider

    client = await paired(serial)
    try:
        version = tuple(int(part) for part in client.product_version.split(".")[:2])
        if version < (17, 0):
            async with DvtProvider(client) as dvt:
                return await work(dvt)
        if version < (17, 4):
            raise UserError("iOS 17.0 到 17.3 不能通过数据线使用这项功能，请升级 iOS")
    except BaseException:
        await client.close()
        raise

    from pymobiledevice3.remote.tunnel_service import CoreDeviceTunnelProxy
    from pymobiledevice3.remote.userspace_tunnel import TunnelProvider, UserspaceRsdTunnel

    first = [client]

    async def provider():
        current = first.pop() if first else await paired(serial)
        try:
            return TunnelProvider(await CoreDeviceTunnelProxy.create(current), current)
        except BaseException:
            await current.close()
            raise

    async with UserspaceRsdTunnel(provider_factory=provider) as rsd, DvtProvider(rsd) as dvt:
        return await work(dvt)


async def screen(dvt):
    from pymobiledevice3.services.dvt.instruments.screenshot import Screenshot

    async with Screenshot(dvt) as camera:
        while True:
            started = time.monotonic()
            clock = time.time_ns()
            picture = await asyncio.wait_for(camera.get_screenshot(), 10)
            elapsed = time.monotonic() - started
            emit(bytes(picture), size=len(picture), time=clock + int(elapsed * 5e8), ms=round(elapsed * 1000))
            # The phone encodes a full-size PNG each time. Leave it at least as
            # long to rest, so that the game is disturbed less.
            await asyncio.sleep(max(0.5 - elapsed, elapsed, 0.05))


async def gpu(dvt):
    from pymobiledevice3.services.dvt.instruments.graphics import Graphics

    async with Graphics(dvt) as graphics:
        samples = aiter(graphics)
        first = True
        while True:
            sample = await asyncio.wait_for(anext(samples), 15)
            if not isinstance(sample, dict):
                continue
            if first:  # Does not cover a full period.
                first = False
                continue
            emit(values={key: value for key, value in sample.items()
                         if isinstance(key, str) and isinstance(value, (int, float)) and not isinstance(value, bool)})


def pick(processes, name):
    """The game is the application in front, or the one called like the Player."""
    apps = [p for p in processes if p.get("isApplication") and p.get("pid", 0) > 0]
    front = [p for p in apps if p.get("foregroundRunning")]
    wanted = "".join(name.split()).casefold()
    for candidates in (front, apps):
        named = [p for p in candidates if wanted and "".join(str(p.get("name", "")).split()).casefold() == wanted]
        if len(named) == 1:
            return named[0]
    if len(front) == 1:
        return front[0]
    raise UserError("无法确定游戏进程，请让游戏保持在前台" + (f"（前台应用有 {len(front)} 个）" if front else ""))


async def memory(dvt, name):
    from pymobiledevice3.services.dvt.instruments.device_info import DeviceInfo
    from pymobiledevice3.services.dvt.instruments.sysmontap import Sysmontap

    async with DeviceInfo(dvt) as info:
        process = pick(await info.proclist(), name)

    async def measure():
        async with await Sysmontap.create(dvt) as tap:
            async for rows in tap.iter_processes():
                for row in rows:
                    if row.get("pid") == process["pid"] and isinstance(row.get("physFootprint"), int):
                        return row
        raise UserError("手机没有返回内存数据")

    row = await asyncio.wait_for(measure(), 15)
    emit(pid=process["pid"], name=process.get("name", ""), bundle=process.get("bundleIdentifier") or "",
         footprint=row["physFootprint"])


def explain(error):
    if isinstance(error, UserError):
        return str(error)
    kind = type(error).__name__
    if isinstance(error, ImportError):
        return "请安装 pymobiledevice3==11.74.0，并检查 UNITYPERF_IOS_PYTHON"
    if "DeveloperMode" in kind:
        return "请在 iPhone 的「设置 → 隐私与安全性 → 开发者模式」里打开开发者模式"
    if any(word in kind for word in ("InvalidService", "NotMounted", "DeveloperDiskImage", "StartService")):
        return (f'iPhone 没有加载开发者镜像。请先打开手机的开发者模式，再在电脑上运行：'
                f'"{sys.executable}" -m pymobiledevice3 mounter auto-mount')
    if any(word in kind for word in ("Pair", "Password", "Passcode", "HostID", "Locked")):
        return "请解锁 iPhone 并点「信任」，然后重试"
    if "Timeout" in kind:
        return "iPhone 没有响应，请确认手机没有锁屏"
    if any(word in kind for word in ("NoDevice", "DeviceNotFound", "ConnectionTerminated", "ConnectionFailed")):
        return "iPhone 已断开，请重新插入数据线"
    return f"{kind}: {error}" if str(error) else kind


if __name__ == "__main__":
    serial, mode = sys.argv[1:3]
    title = sys.argv[3] if len(sys.argv) > 3 else ""
    try:
        asyncio.run(run(serial, {"screen": screen, "gpu": gpu, "memory": lambda dvt: memory(dvt, title)}[mode]))
    except Exception as exc:
        emit(error=explain(exc))
        sys.exit(1)
