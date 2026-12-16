# qrenderdoc --python: run the original Qt workspace and its own replay backend.
# Only our own window is attached. No existing RenderDoc process is touched.
import ctypes
import json
import os
import time
from ctypes import wintypes
import renderdoc as rd
import qrenderdoc as qr

JOB = os.environ["UNITYPERF_STUDIO_JOB"]
PANELS = {
    "texture": "TextureViewer", "mesh": "MeshPreview", "pipeline": "PipelineViewer",
    "events": "EventBrowser", "api": "APIInspector", "timeline": "TimelineBar",
    "resources": "ResourceInspector", "counters": "PerformanceCounterViewer",
    "stats": "StatisticsViewer", "messages": "DebugMessageView",
    "comments": "CommentView", "python": "PythonShell", "diagnostics": "DiagnosticLogView",
}


def path(name):
    return os.path.join(JOB, name)


def publish(state):
    with open(path("tmp.json"), "w", encoding="utf8") as f:
        json.dump(state, f)
    for attempt in range(10):
        try:
            os.replace(path("tmp.json"), path("status.json"))
            return
        except PermissionError:
            if attempt == 9:
                raise
            time.sleep(0.02)


def run(ctx):
    from PySide2.QtCore import Qt, QEventLoop, QTimer
    from PySide2.QtGui import QWindow
    from PySide2.QtWidgets import QApplication
    with open(path("request.json"), encoding="utf8") as f:
        req = json.load(f)
    user = ctypes.windll.user32
    user.GetParent.restype = wintypes.HWND
    host = wintypes.HWND(req["host"])
    owner = wintypes.DWORD()

    def valid_host():
        return (user.GetWindowThreadProcessId(host, ctypes.byref(owner)) and
                owner.value == req["parentPID"])

    if not valid_host() or os.path.exists(path("close")):
        return
    window = ctx.GetMainWindow().Widget()
    original = window.saveGeometry()
    flags = window.windowFlags()
    foreign = QWindow.fromWinId(req["host"])
    if not foreign:
        raise RuntimeError("当前 RenderDoc 不支持嵌入，请使用外部打开")
    window.setWindowFlags(Qt.Window | Qt.FramelessWindowHint)
    window.winId()
    native = window.windowHandle()
    native.setParent(foreign)
    hwnd = wintypes.HWND(int(window.winId()))
    if user.GetParent(hwnd) != host.value:
        raise RuntimeError("无法附加 RenderDoc 工作区，请使用外部打开")
    previous = None
    ratio = req["ratio"]

    def layout():
        nonlocal ratio, previous
        if os.path.isfile(path("ratio")):
            with open(path("ratio")) as f:
                value = f.read()
            if value:
                ratio = float(value)
                os.unlink(path("ratio"))
        rect = wintypes.RECT()
        if not user.GetClientRect(host, ctypes.byref(rect)) or not rect.bottom:
            return
        y = round(rect.bottom * ratio)
        size = (0, y, rect.right, rect.bottom - y)
        if previous != size:
            user.SetWindowPos(hwnd, 0, *size, 0x0010 | 0x0040)
            previous = size

    window.showNormal()
    layout()
    filename = req["path"]
    ctx.LoadCapture(filename, rd.ReplayOptions(), filename, False, True)
    if not ctx.IsCaptureLoaded():
        raise RuntimeError("本机无法回放此文件，请使用 RenderDoc 连接原设备回放")
    event = req["eventId"]
    if not event:
        # Present/SwapBuffers has no vertex data. Start on the last draw so
        # the mesh and pipeline views work immediately on Android captures.
        action = ctx.GetLastAction()
        while action and not action.flags & (rd.ActionFlags.Drawcall | rd.ActionFlags.Dispatch):
            action = action.previous
        if action:
            event = action.eventId
    if event and ctx.GetAction(event):
        ctx.SetEventID([], event, event, True)
    ctx.ShowTextureViewer()
    ctx.RaiseDockWindow(ctx.GetTextureViewer().Widget())
    loop = QEventLoop()
    timer = QTimer()
    state = dict(phase="ready", panel="texture", message="")
    last = None

    def detach():
        window.hide()
        native.setParent(None)
        window.setWindowFlags(flags)
        window.restoreGeometry(original)
        window.show()
        window.raise_()
        state["phase"] = "detached"

    def tick():
        nonlocal last
        try:
            if not window.isVisible():
                if state["phase"] != "detached":
                    state["phase"] = "closed"
                publish(state)
                loop.quit()
                return
            if state["phase"] == "detached":
                return
            if QApplication.activeModalWidget() is not None:
                return
            loaded = ctx.IsCaptureLoaded()
            state.update(path=ctx.GetCaptureFilename() if loaded else "",
                         eventId=ctx.CurEvent() if loaded else 0,
                         modified=bool(loaded and ctx.GetCaptureModifications() !=
                                       qr.CaptureModifications.NoModifications))
            if not valid_host() or os.path.exists(path("close")) or os.path.exists(path("show-detach")):
                # Keep unsaved edits alive if the user returns to UnityPerf.
                if state["modified"] or os.path.exists(path("show-detach")):
                    detach()
                else:
                    # MainWindow.closeEvent persists embedded geometry into the
                    # desktop layout. Close the replay without saving that layout.
                    if loaded:
                        ctx.CloseCapture()
                    window.hide()
                    state["phase"] = "closed"
                    loop.quit()
                publish(state)
                return
            layout()
            for name, viewer in PANELS.items():
                command = path("show-" + name)
                if os.path.exists(command):
                    os.unlink(command)
                    getattr(ctx, "Show" + viewer)()
                    widget = getattr(ctx, "Get" + viewer)().Widget()
                    ctx.RaiseDockWindow(widget)
                    state.update(panel=name, message="")
            if last != state:
                publish(state)
                last = state.copy()
        except Exception as error:
            if not valid_host() or os.path.exists(path("close")):
                loop.quit()
                return
            state["message"] = str(error)
            if state != last:
                publish(state)
                last = state.copy()

    timer.timeout.connect(tick)
    timer.start(90)
    loop.exec_()
    timer.stop()


try:
    run(pyrenderdoc)
except Exception as error:
    publish(dict(phase="error", message=str(error)))
raise SystemExit()
