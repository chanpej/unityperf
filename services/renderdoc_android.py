# Executed by qrenderdoc --python using its own version-matched renderdoc module.
# No SDK paths, package names or code are interpolated into the script.
import json
import os
import time
import renderdoc as rd

job = os.environ["UNITYPERF_RDC_JOB"]
state = {"api": "", "version": rd.GetVersionString(), "captures": []}


def path(name):
    return os.path.join(job, name)


def report(phase, message=""):
    state.update(phase=phase, message=message)
    with open(path("pending.json"), "w", encoding="utf-8") as f:
        json.dump(state, f)
    # Windows may briefly deny replacement while Go is reading the last state.
    for attempt in range(6):
        try:
            os.replace(path("pending.json"), path("state.json"))
            return
        except PermissionError:
            if attempt == 5:
                raise
            time.sleep(0.03)


def stopping():
    return os.path.exists(path("stop"))


def check(result, action):
    if not result.OK():
        raise RuntimeError(action + "：" + result.Message())


def capture_loop(control, output):
    types = rd.TargetControlMessageType
    report("waiting")
    pending = None
    partial = os.path.join(output, "copy.rdc.part")
    deadline = time.monotonic() + 90
    while not stopping():
        msg = control.ReceiveMessage(None)
        if msg.type == types.Disconnected or not control.Connected():
            raise RuntimeError("游戏已退出或 RenderDoc 连接中断")
        if msg.type == types.RegisterAPI and msg.apiUse.presenting:
            if not msg.apiUse.supported:
                raise RuntimeError(msg.apiUse.name + " 不支持抓帧：" + msg.apiUse.supportMessage)
            state["api"] = msg.apiUse.name
        # Reattaching also sends NewCapture messages for earlier captures.
        # Drain that backlog before allowing the first user-triggered capture.
        elif msg.type == types.Noop and state["api"] and state["phase"] == "waiting":
            report("ready")
        elif msg.type == types.NewCapture and state["phase"] == "capturing":
            data = msg.newCapture
            pending = (data.captureId, data.frameNumber, data.byteSize)
            report("copying")
            control.CopyCapture(pending[0], partial)
        elif msg.type == types.CaptureCopied and pending and msg.newCapture.captureId == pending[0]:
            capture_id, frame, size = pending
            actual = os.path.getsize(partial)
            if not actual or (size and actual != size):
                raise RuntimeError("抓帧文件回传不完整，请检查设备连接和磁盘空间")
            capture = rd.OpenCaptureFile()
            try:
                check(capture.OpenFile(partial, "", None), "无法验证抓帧文件")
                driver = capture.DriverName()
            finally:
                capture.Shutdown()
            name = "frame-{}-{}.rdc".format(frame, len(state["captures"]) + 1)
            os.replace(partial, os.path.join(output, name))
            state["captures"].append(dict(name=name, frame=frame, size=actual, api=driver))
            # Release only our own verified copy from the mobile target.
            control.DeleteCapture(capture_id)
            pending = None
            report("ready")
        if state["phase"] == "ready" and os.path.exists(path("trigger")):
            report("capturing")
            os.unlink(path("trigger"))
            control.TriggerCapture(1)
            deadline = time.monotonic() + 120
        if state["phase"] != "ready" and time.monotonic() > deadline:
            raise RuntimeError("等待游戏绘制或回传超时，请确认游戏在前台并检查 ADB 连接")
        time.sleep(0.015)


def connect(url, ident, package):
    # ExecuteAndInject briefly owns the slot as "testConnection". Give the
    # handshake time to close without ever kicking off another client.
    for _ in range(10):
        if stopping():
            return None
        control = rd.CreateTargetControl(url, ident, "UnityPerf", False)
        if control:
            owner = control.GetBusyClient()
            if control.Connected() and not owner:
                if control.GetTarget() == package:
                    return control
                control.Shutdown()
                raise RuntimeError("RenderDoc 目标与所选包名不符，已取消连接")
            control.Shutdown()
            if owner and owner != "testConnection":
                raise RuntimeError("抓帧目标正由其他 RenderDoc 客户端控制")
        time.sleep(0.4)
    raise RuntimeError("未连接到 RenderDoc 目标，请使用「重启游戏并连接」")


def run():
    with open(path("request.json"), encoding="utf-8") as f:
        req = json.load(f)
    report("connecting")
    serial = req["serial"]
    url = "adb://" + serial
    adb = rd.GetDeviceProtocolController("adb")
    if not adb:
        raise RuntimeError("请选择带 Android 支持的 RenderDoc 通用版")
    for attempt in range(4):
        if stopping():
            return
        if serial in adb.GetDevices():
            break
        time.sleep(1)
    else:
        raise RuntimeError("RenderDoc 未找到所选的 ADB 设备，请刷新后重试")
    if stopping():
        return
    if req["attach"]:
        ident = rd.EnumerateRemoteTargets(url, 0)
        if not ident:
            raise RuntimeError("未发现已启用 RenderDoc 的游戏，请使用「重启游戏并连接」")
        control = connect(url, ident, req["packageId"])
        if control:
            try:
                capture_loop(control, req["output"])
            finally:
                control.Shutdown()
        return
    existing = rd.CheckRemoteServerConnection(url)
    if existing.code == rd.ResultCode.NetworkRemoteBusy:
        raise RuntimeError("手机端 RenderDoc 已被占用，请先结束其他抓帧会话")
    if not existing.OK():
        check(adb.StartRemoteServer(url), "手机端 RenderDoc 启动失败")
    if stopping():
        return
    status, server = rd.CreateRemoteServerConnection(url)
    check(status, "无法连接手机端 RenderDoc")
    control = None
    try:
        if stopping():
            return
        report("launching")
        result = server.ExecuteAndInject(req["packageId"] + "/" + req["activity"],
                                         "", "", [], rd.CaptureOptions())
        check(result.result, "RenderDoc 无法启动目标应用")
        if stopping():
            return
        if not result.ident:
            raise RuntimeError("游戏未返回有效的 RenderDoc 连接")
        control = connect(url, result.ident, req["packageId"])
        if control:
            capture_loop(control, req["output"])
    finally:
        if control:
            control.Shutdown()
        server.ShutdownConnection()
        # Android resets device capture settings on its background worker.
        time.sleep(1)


try:
    run()
    report("stopped")
except Exception as error:
    report("error", str(error))
# qrenderdoc otherwise proceeds to open its main window after the script.
raise SystemExit()
