using System;
using System.IO;

namespace TaskRecorder;

/// <summary>Keeps the errors that nobody has expected, for whoever wants to report them.</summary>
/// <param name="folder">Where the file belongs.</param>
internal sealed class ErrorLog(string folder)
{
    private const long Longest = 1 << 20;

    private string last = "";

    public string File { get; } = Path.Combine(folder, "window.log");

    public void Write(Exception error)
    {
        string text = error.ToString();
        if (text == last)
        {
            return; // an error in what is shown comes back with every tick
        }
        last = text;
        try
        {
            var file = new FileInfo(File);
            if (file.Exists && file.Length > Longest)
            {
                string old = File + ".old";
                System.IO.File.Delete(old);
                file.MoveTo(old);
            }
            System.IO.File.AppendAllText(File, $"{DateTime.UtcNow:u} {text}{Environment.NewLine}");
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            // There is nowhere left to say it.
        }
    }
}
