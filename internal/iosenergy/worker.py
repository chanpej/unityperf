"""Single-device Xcode Energy Gauge worker. stdout is a JSON-lines stream."""
import asyncio
import json
import math
import sys
import time

from pymobiledevice3 import usbmux
from pymobiledevice3.lockdown import create_using_usbmux
from pymobiledevice3.pair_records import create_pairing_records_cache_folder, get_local_pairing_record
from pymobiledevice3.remote.tunnel_service import CoreDeviceTunnelProxy
from pymobiledevice3.remote.userspace_tunnel import TunnelProvider, UserspaceRsdTunnel
from pymobiledevice3.services.dvt.instruments.device_info import DeviceInfo
from pymobiledevice3.services.dvt.instruments.dvt_provider import DvtProvider
from pymobiledevice3.services.dvt.instruments.energy_monitor import EnergyMonitor


def emit(**fields):
    print(json.dumps(fields, allow_nan=False), flush=True)


async def main(target, list_only=False):
    phones = [d for d in await usbmux.list_devices() if d.connection_type == 'USB']
    if len(phones) != 1:
        raise ValueError('Connect one iPhone via USB (%d found)' % len(phones))
    serial = phones[0].serial

    async def provider():
        # A valid local pairing can coexist with an expired Apple Devices record.
        cached = get_local_pairing_record(serial, create_pairing_records_cache_folder())
        client = await create_using_usbmux(serial=serial, autopair=False, pair_record=cached)
        try:
            if not client.paired:
                await client.close()
                client = await create_using_usbmux(serial=serial, pair_timeout=8)
            return TunnelProvider(await CoreDeviceTunnelProxy.create(client), client)
        except BaseException:
            await client.close()
            raise

    async with UserspaceRsdTunnel(provider_factory=provider) as rsd, DvtProvider(rsd) as dvt, DeviceInfo(dvt) as info:
        while True:
            processes = await info.proclist()
            if list_only:
                rows = [dict(pid=p['pid'], name=p['name'], bundle=p.get('bundleIdentifier') or '')
                        for p in processes if p.get('pid', 0) > 0 and p.get('name')]
                emit(processes=sorted(rows, key=lambda p: (not bool(p['bundle']), p['name'].casefold(), p['pid'])))
                return
            candidates = [p for p in processes if target in (str(p['pid']), p.get('bundleIdentifier'), p.get('name'))]
            if len(candidates) != 1:
                emit(status='等待唯一匹配的进程：' + target)
                await asyncio.sleep(2)
                continue
            proc = candidates[0]
            pid = proc['pid']
            async with EnergyMonitor(dvt, [pid]) as monitor:
                check = time.monotonic() + 2
                samples = aiter(monitor)
                while True:
                    reply = await asyncio.wait_for(anext(samples), 12)
                    row = reply.get(pid, reply.get(str(pid), {}))
                    costs = [row.get('energy.' + key + '.cost') for key in ('cpu','gpu','networking','display')]
                    values = [row.get('energy.cost'), *costs]
                    if isinstance(values[0], (float,int)) and values[0] >= 0:
                        emit(pid=pid, name=proc['name'], device=rsd.udid, seconds=row.get('kIDEGaugeSecondsSinceInitialQueryKey', 0), values=[v if isinstance(v,(float,int)) and math.isfinite(v) and v >= 0 else None for v in values])
                    if time.monotonic() >= check:
                        if not any(p['pid']==pid and p.get('startDate')==proc.get('startDate') for p in await info.proclist()):
                            emit(status='目标进程已退出')
                            break
                        check = time.monotonic() + 2
                    await asyncio.sleep(0.08)


if __name__ == '__main__':
    try:
        asyncio.run(main(sys.argv[1], len(sys.argv) > 2 and sys.argv[2] == '--list'))
    except Exception as exc:
        emit(status=str(exc) or type(exc).__name__)
        sys.exit(1)
