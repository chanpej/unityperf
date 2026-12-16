# Runs inside qrenderdoc --python. Only the local replay controller is used.
import base64
import json
import os
import time
from functools import lru_cache

import renderdoc as rd


JOB = os.environ["UNITYPERF_REPLAY_JOB"]


def path(name):
    return os.path.join(JOB, name)


def read(name):
    with open(path(name), encoding="utf-8-sig") as stream:
        return json.load(stream)


def publish(name, data):
    temp = path(name + ".tmp")
    with open(temp, "w", encoding="utf-8") as stream:
        json.dump(data, stream, ensure_ascii=False, separators=(",", ":"))
    for attempt in range(10):
        try:
            os.replace(temp, path(name))
            return
        except PermissionError:
            # Windows can deny replacement briefly while the Go side is reading.
            if attempt == 9:
                raise
            time.sleep(0.03)


def check(result, message):
    if not result.OK():
        raise RuntimeError(message + "：" + result.Message())

def rid(resource):
    # Backbuffer IDs can exceed JavaScript's safe integer range.
    return str(resource).split("::")[-1]


def label(value):
    return str(value).split(".")[-1]


def kind(flags):
    f = rd.ActionFlags
    for flag, name in ((f.Drawcall, "draw"), (f.Dispatch, "dispatch"), (f.Clear, "clear"),
                       (f.Copy, "copy"), (f.Resolve, "resolve"), (f.Present, "present"),
                       (f.PushMarker | f.SetMarker | f.PopMarker, "marker")):
        if flags & flag:
            return name
    return "other"


def row(name, value):
    return dict(name=name, value=str(value))


def group(name, rows):
    return dict(name=name, rows=rows)


def preview(controller, texture):
    # SaveTexture writes at full mip resolution. Prefer an existing mip for
    # very large textures, then scale in qrenderdoc's bundled Qt.
    mip = 0
    while mip + 1 < texture.mips and max(texture.width, texture.height) >> mip > 2048:
        mip += 1
    width, height = max(1, texture.width >> mip), max(1, texture.height >> mip)
    if width * height > 16777216:
        raise ValueError("纹理过大，请在 RenderDoc 中查看原图")
    save = rd.TextureSave()
    save.resourceId = texture.resourceId
    save.mip = mip
    save.slice.sliceIndex = 0
    save.alpha = rd.AlphaMapping.Discard
    if texture.creationFlags & rd.TextureCategory.DepthTarget:
        save.channelExtract = 0
    try:
        from PySide2.QtCore import QBuffer, QIODevice, Qt
        from PySide2.QtGui import QImage
        # RenderDoc 1.34 for Windows has no Qt JPEG codec. BMP avoids
        # compressing a full-sized PNG before scaling it to preview size.
        save.destType = rd.FileType.BMP
    except ImportError:
        save.destType = rd.FileType.JPG
        save.jpegQuality = 85
    filename = path("texture.bmp" if save.destType == rd.FileType.BMP else "texture.jpg")
    try:
        check(controller.SaveTexture(save, filename), "无法导出纹理")
        if save.destType == rd.FileType.JPG:
            if os.path.getsize(filename) > 8 * 1024 * 1024:
                raise ValueError("纹理预览过大，请在 RenderDoc 中查看原图")
            with open(filename, "rb") as stream:
                return "data:image/jpeg;base64," + base64.b64encode(stream.read()).decode("ascii")
        image = QImage(filename)
        if image.isNull():
            raise ValueError("无法读取纹理图像")
        if max(image.width(), image.height()) > 1280:
            image = image.scaled(1280, 1280, Qt.KeepAspectRatio, Qt.SmoothTransformation)
        buf = QBuffer()
        buf.open(QIODevice.WriteOnly)
        if not image.save(buf, "PNG"):
            raise ValueError("无法生成纹理预览")
        return "data:image/png;base64," + base64.b64encode(buf.data().data()).decode("ascii")
    finally:
        if os.path.exists(filename):
            os.unlink(filename)


class Replay:
    def __init__(self, controller, api):
        self.controller = controller
        self.names = {rid(r.resourceId): r.name for r in controller.GetResources()}
        self.textures = {rid(t.resourceId): t for t in controller.GetTextures()}
        textures = [dict(id=key, name=self.resource(key), width=t.width,
                         height=t.height, format=t.format.Name())
                    for key, t in self.textures.items()]
        self.events = {}
        self.current = None
        actions = []
        structured = controller.GetStructuredFile()
        stack = [(a, 0) for a in reversed(controller.GetRootActions())]
        last_draw = last_output = 0
        while stack:
            action, depth = stack.pop()
            stack.extend((a, depth + 1) for a in reversed(action.children))
            event = action.eventId
            category = kind(action.flags)
            name = action.GetName(structured) or label(action.flags)
            self.events[event] = action
            actions.append(dict(eventId=event, name=name, depth=depth, kind=category,
                                vertices=action.numIndices, instances=action.numInstances))
            if category == "draw":
                last_draw = event
                if any(rid(t) in self.textures for t in action.outputs):
                    last_output = event
        self.default = last_output or last_draw or (actions[-1]["eventId"] if actions else 0)
        self.index = dict(api=api, version=rd.GetVersionString(),
                          frame=controller.GetFrameInfo().frameNumber, defaultEvent=self.default,
                          actions=actions, textures=textures, error="")

    def resource(self, key):
        return self.names.get(key) or "Resource " + key

    def targets(self, action, pipe):
        outputs = []
        rows = []

        def add(name, target):
            key = rid(target)
            if key in self.textures and key not in outputs:
                outputs.append(key)
                t = self.textures[key]
                rows.append(row(name, "{} · {} × {} · {}".format(
                    self.resource(key), t.width, t.height, t.format.Name())))

        if action.copyDestination != rd.ResourceId.Null():
            add("目标", action.copyDestination)
        for slot, target in enumerate(action.outputs):
            add("颜色 {}".format(slot), target)
        if not outputs and kind(action.flags) == "draw":
            for slot, desc in enumerate(pipe.GetOutputTargets()):
                add("颜色 {}".format(slot), desc.resource)
        add("深度", action.depthOut)
        if kind(action.flags) == "draw":
            add("深度", pipe.GetDepthTarget().resource)
        return outputs, rows

    def shader(self, pipe, stage, title):
        shader = pipe.GetShader(stage)
        if shader == rd.ResourceId.Null():
            return None
        rows = [row("着色器", self.resource(rid(shader))),
                row("入口", pipe.GetShaderEntryPoint(stage) or "—")]
        reflection = pipe.GetShaderReflection(stage)
        if reflection:
            rows.append(row("编码", label(reflection.encoding)))
            rows.append(row("输入 / 输出", "{} / {}".format(
                len(reflection.inputSignature), len(reflection.outputSignature))))
            for used in pipe.GetReadOnlyResources(stage):
                key = rid(used.descriptor.resource)
                if key in self.textures:
                    i = used.access.index
                    bindings = reflection.readOnlyResources
                    name = bindings[i].name if 0 <= i < len(bindings) else ""
                    rows.append(row(name or "纹理", self.resource(key)))
        return group(title, rows)

    def raster(self, pipe):
        view = pipe.GetViewport(0)
        rows = [row("视口", "{:g} × {:g} @ {:g}, {:g}".format(
            view.width, view.height, view.x, view.y))]
        if pipe.IsCaptureGL():
            state = self.controller.GetGLPipelineState()
            raster, depth = state.rasterizer.state, state.depthState
            test, write = depth.depthEnable, depth.depthWrites
        elif pipe.IsCaptureVK():
            state = self.controller.GetVulkanPipelineState()
            raster, depth = state.rasterizer, state.depthStencil
            test, write = depth.depthTestEnable, depth.depthWriteEnable
        else:
            return group("光栅化", rows)
        rows.extend([row("剔除", label(raster.cullMode)),
                     row("正面", "逆时针" if raster.frontCCW else "顺时针"),
                     row("深度测试", label(depth.depthFunction) if test else "关闭"),
                     row("深度写入", "开启" if write else "关闭")])
        blends = pipe.GetColorBlends()
        if blends:
            b = blends[0].colorBlend
            blend = "{} · {} / {}".format(label(b.operation), label(b.source), label(b.destination))
            rows.append(row("混合 0", blend if blends[0].enabled else "关闭"))
        return group("光栅化与深度", rows)

    def details(self, action, pipe):
        category = kind(action.flags)
        rows = [row("事件", action.eventId), row("标记", label(action.flags))]
        stages = []
        if category == "draw":
            indexed = action.flags & rd.ActionFlags.Indexed
            rows.extend([row("拓扑", label(pipe.GetPrimitiveTopology())),
                         row("索引数" if indexed else "顶点数", action.numIndices),
                         row("实例数", action.numInstances),
                         row("起始索引" if indexed else "起始顶点",
                             action.indexOffset if indexed else action.vertexOffset)])
            stages = [(rd.ShaderStage.Vertex, "顶点着色器"), (rd.ShaderStage.Pixel, "片元着色器")]
        elif category == "dispatch":
            rows.append(row("线程组", " × ".join(map(str, action.dispatchDimension))))
            stages = [(rd.ShaderStage.Compute, "计算着色器")]
        if action.copySource != rd.ResourceId.Null():
            rows.append(row("源资源", self.resource(rid(action.copySource))))
        yield group("事件详情", rows)
        if category == "draw":
            inputs = [row(v.name or "属性", "{} · 槽 {} +{}".format(
                v.format.Name(), v.vertexBuffer, v.byteOffset))
                      for v in pipe.GetVertexInputs() if v.used]
            if inputs:
                yield group("顶点输入", inputs)
            yield self.raster(pipe)
        for stage, title in stages:
            info = self.shader(pipe, stage, title)
            if info:
                yield info

    def query(self, event, texture):
        if event not in self.events:
            raise ValueError("该帧中没有对应事件")
        if event != self.current:
            self.controller.SetFrameEvent(event, True)
            self.current = event
        action = self.events[event]
        pipe = self.controller.GetPipelineState()
        outputs, rows = self.targets(action, pipe)
        key = texture or (outputs[0] if outputs else "")
        result = dict(eventId=event, textureId=key, outputs=outputs, image="",
                      groups=[], message="", error="")
        if rows:
            result["groups"].append(group("渲染输出", rows))
        try:
            result["groups"].extend(self.details(action, pipe))
        except Exception as error:
            # Driver-specific metadata must not prevent inspecting the texture.
            result["message"] = "部分管线信息不可用：" + str(error)
        if not key:
            result["message"] = "此事件没有可预览的输出，可在纹理列表中选择资源"
        elif key not in self.textures:
            raise ValueError("该帧中没有对应纹理")
        else:
            try:
                result["image"] = preview(self.controller, self.textures[key])
            except Exception as error:
                result["message"] = "纹理预览不可用：" + str(error)
        return result


def serve(replay):
    publish("index.json", replay.index)
    # Revisiting an event otherwise replays the entire frame. Cache a few
    # immutable previews per file, keeping the request sequence separate.
    query = lru_cache(maxsize=6)(replay.query)
    deadline = time.monotonic() + 1800
    while not os.path.exists(path("stop")) and time.monotonic() < deadline:
        if not os.path.exists(path("query.json")):
            time.sleep(0.04)
            continue
        seq = 0
        try:
            try:
                request = read("query.json")
            finally:
                os.unlink(path("query.json"))
            seq = request["seq"]
            result = query(request.get("eventId") or replay.default, request.get("textureId", ""))
        except Exception as error:
            result = dict(error=str(error))
        publish("reply.json", dict(result, seq=seq))
        deadline = time.monotonic() + 1800


def run():
    capture = rd.OpenCaptureFile()
    try:
        check(capture.OpenFile(read("request.json")["path"], "", None), "无法读取抓帧文件")
        # Android captures often report SuggestRemote but replay locally on a
        # compatible desktop GPU. OpenCapture is the definitive local test.
        status, controller = capture.OpenCapture(rd.ReplayOptions(), None)
        check(status, "本机无法回放此抓帧，请使用 RenderDoc 在原设备回放")
        try:
            serve(Replay(controller, capture.DriverName()))
        finally:
            controller.Shutdown()
    finally:
        capture.Shutdown()


try:
    run()
except Exception as error:
    publish("index.json", {"error": str(error)})
finally:
    # Do not open the GUI after completion or a failed replay.
    raise SystemExit()
