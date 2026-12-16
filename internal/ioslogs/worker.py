"""USB log reader. The syslog connection and the crash-report service do not use DVT."""
import asyncio
import hashlib
import json
import os
import posixpath
import sys
import threading
from contextlib import asynccontextmanager


def emit(**fields):
    print(json.dumps(fields, ensure_ascii=True, separators=(",", ":")), flush=True)


class UserError(Exception):
    pass


@asynccontextmanager
async def phone(expected):
    from pymobiledevice3 import usbmux
    from pymobiledevice3.lockdown import create_using_usbmux
    from pymobiledevice3.pair_records import create_pairing_records_cache_folder, get_local_pairing_record

    phones = [p for p in await usbmux.list_devices() if p.connection_type == "USB"]
    if not phones:
        raise UserError("未检测到 iPhone，请用 USB 连接、解锁手机并信任这台电脑。")
    if len(phones) != 1:
        raise UserError("请只连接一台 iPhone，避免读取其他设备的日志。")
    serial = phones[0].serial
    device = hashlib.sha256(serial.encode()).hexdigest()
    if expected and device != expected:
        raise UserError("iPhone 已更换，请刷新报告列表。")
    cached = get_local_pairing_record(serial, create_pairing_records_cache_folder())
    client = await create_using_usbmux(serial=serial, connection_type="USB", autopair=False, pair_record=cached)
    if not client.paired:
        await client.close()
        client = await create_using_usbmux(serial=serial, connection_type="USB", pair_timeout=15)
    try:
        yield client, device
    finally:
        await client.close()


def entry(row):
    label = row.label
    return dict(time=row.timestamp.strftime("%H:%M:%S.%f")[:-3], pid=row.pid,
                process=posixpath.basename(row.filename), image=posixpath.basename(row.image_name),
                level=row.level.name or str(int(row.level)),
                category=" / ".join(filter(None, [label.subsystem, label.category])) if label else "",
                message=row.message[:16384] + ("…" if len(row.message) > 16384 else ""))


async def live(client):
    from pymobiledevice3.services.os_trace import OsTraceService
    async with OsTraceService(client) as trace:
        emit(ready=True)
        async for row in trace.syslog():
            emit(row=entry(row))


async def reports(client, device, mode, name):
    from pymobiledevice3.services.afc import AfcService
    async with AfcService(client, service_name="com.apple.crashreportcopymobile") as afc:
        if mode == "list":
            names = await afc.listdir("/")
            if "Retired" in names:
                names.extend("Retired/" + f for f in await afc.listdir("/Retired"))
            emit(device=device, names=[f for f in names if f.lower().endswith(
                (".ips", ".ips.synced", ".crash", ".panic", ".spin", ".hang", ".diag", ".log"))])
            return
        # The host checks the allowlist before launching this worker. Only open regular files.
        filename = "/" + name
        info = await afc.stat(filename)
        size = info["st_size"]
        if info["st_ifmt"] != "S_IFREG" or not size:
            raise UserError("报告为空或不是普通文件，请刷新后重试。")
        if mode == "copy" and size > 128 * 1024 * 1024:
            raise UserError("报告超过 128 MiB，请使用系统工具导出。")
        count = min(size, 2 * 1024 * 1024) if mode == "preview" else size
        handle = await afc.fopen(filename, "r")
        try:
            emit(size=size, count=count)
            while count:
                data = await afc.fread(handle, min(count, 512 * 1024))
                if not data:
                    raise UserError("文件回传中断，请重新读取。")
                sys.stdout.buffer.write(data)
                count -= len(data)
        finally:
            await afc.fclose(handle)


async def main(mode, expected="", name=""):
    async with phone(expected) as (client, device):
        if mode == "stream":
            await live(client)
        else:
            await reports(client, device, mode, name)


def watch_parent():
    os.read(sys.stdin.fileno(), 1)
    os._exit(0)


if __name__ == "__main__":
    if sys.argv[1] == "stream":
        threading.Thread(target=watch_parent, daemon=True).start()
    try:
        asyncio.run(main(*sys.argv[1:]))
    except Exception as exc:
        kind = type(exc).__name__
        if isinstance(exc, UserError):
            error = str(exc)
        elif isinstance(exc, ImportError):
            error = "请安装 pymobiledevice3==11.74.0，并检查 UNITYPERF_IOS_PYTHON。"
        elif any(word in kind for word in ("Pair", "Password", "Passcode", "HostID", "Locked")):
            error = "请解锁 iPhone，点按「信任」后重新连接。"
        elif "FileNotFound" in kind:
            error = "手机上的报告已移走，请刷新列表。"
        else:
            error = "iOS 日志连接失败，请检查 USB、Apple 驱动和信任状态（" + kind + "）。"
        emit(error=error)
        sys.exit(1)
