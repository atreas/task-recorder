using System;

namespace TaskRecorder.Connection;

/// <summary>The recorder does not do what was asked. The message says why, and is for the user.</summary>
public class RecorderException : Exception
{
    public RecorderException() { }

    public RecorderException(string message)
        : base(message) { }

    public RecorderException(string message, Exception? inner)
        : base(message, inner) { }
}

/// <summary>The recorder does not run, or does not answer.</summary>
public sealed class RecorderOfflineException : RecorderException
{
    public RecorderOfflineException() { }

    public RecorderOfflineException(string message)
        : base(message) { }

    public RecorderOfflineException(string message, Exception? inner)
        : base(message, inner) { }
}
