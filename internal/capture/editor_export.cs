using System;
using System.IO;
using System.Reflection;
using UnityEditor;
using UnityEditorInternal;
using UnityEngine;

public static class UnityPerfExport
{
    public static void Run() => Process(false);
    public static void Verify() => Process(true);

    static void Process(bool verify)
    {
        try
        {
            if (!Application.unityVersion.StartsWith("2022.", StringComparison.Ordinal))
                throw new InvalidOperationException("Unity 2022 Editor is required.");

            var history = typeof(ProfilerDriver).GetMethod("SetMaxFrameHistoryLength", BindingFlags.Public | BindingFlags.NonPublic | BindingFlags.Static);
            if (history == null)
                throw new InvalidOperationException("The Editor does not expose the Profiler history limit.");
            const int historyLimit = 2000;
            history.Invoke(null, new object[] { historyLimit });

            string source = Path.GetFullPath(verify ? "aligned.data" : "capture.raw");
            string output = Path.GetFullPath("capture.data");
            if (!ProfilerDriver.LoadProfile(source, false) || ProfilerDriver.firstFrameIndex < 0)
                throw new InvalidOperationException($"Editor {Application.unityVersion} rejected this recording. Select the matching Unity or Tuanjie 2022 Editor.");

            int count = ProfilerDriver.lastFrameIndex - ProfilerDriver.firstFrameIndex + 1;
            if (count >= historyLimit && ProfilerDriver.firstFrameIndex > 1)
                throw new InvalidOperationException("The recording exceeds the Editor's frame history limit. Export a shorter recording.");
            if (!verify) ProfilerDriver.SaveProfile(output);
            if (!verify && (!File.Exists(output) || !ProfilerDriver.LoadProfile(output, false) ||
                ProfilerDriver.firstFrameIndex < 0 || ProfilerDriver.lastFrameIndex - ProfilerDriver.firstFrameIndex + 1 != count))
                throw new InvalidOperationException("The saved profile could not be reopened with the same frame count.");

            File.WriteAllText(verify ? "Verify.txt" : "Run.txt", count.ToString(System.Globalization.CultureInfo.InvariantCulture));
        }
        catch (Exception exception)
        {
            File.WriteAllText(verify ? "Verify.txt" : "Run.txt", exception.GetBaseException().Message);
            EditorApplication.Exit(1);
        }
    }
}
