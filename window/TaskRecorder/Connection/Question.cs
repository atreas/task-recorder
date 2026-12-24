using TaskRecorder.Model;

namespace TaskRecorder.Connection;

/// <summary>What the window wants to know.</summary>
/// <param name="Range">How much time to show.</param>
/// <param name="Mode">What makes a row.</param>
/// <param name="End">The end of the visible time, or null to follow the present.</param>
/// <param name="Group">The row whose processes are wanted, or null.</param>
/// <param name="Process">The process whose details are wanted, or null.</param>
/// <param name="Threads">Whether the load of each thread of the processor is wanted.</param>
public sealed record Question(TimeRange Range, GroupMode Mode, long? End, string? Group, string? Process, bool Threads);
