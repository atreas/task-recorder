using System;
using System.Threading.Tasks;
using System.Windows;
using TaskRecorder.Connection;
using TaskRecorder.Dialogs;
using TaskRecorder.Model;

namespace TaskRecorder.Views;

/// <summary>The processes that a row stands for, and what the user can do with them.</summary>
/// <param name="recorder">Does it.</param>
/// <param name="owner">The window that shows the row.</param>
/// <param name="key">The key of the row.</param>
/// <param name="mode">What kind of row it is.</param>
public sealed class Target(IRecorder recorder, Window owner, string key, GroupMode mode)
{
    public void Stop() => new StopDialog(recorder, key, mode) { Owner = owner }.ShowDialog();

    public void ChooseThreads() => new AffinityDialog(this) { Owner = owner }.ShowDialog();

    /// <summary>How the processor is shared out to them now.</summary>
    public Task<TuneAnswer> GetTuningAsync() => TuneAsync(new TuneRequest());

    /// <param name="threads">Those of the processor that they may run on, as bits.</param>
    public Task<TuneAnswer> SetThreadsAsync(ulong threads) => TuneAsync(new TuneRequest { Threads = threads });

    public async Task SetPriorityAsync(string priority)
    {
        string? problem;
        try
        {
            problem = Problem(await TuneAsync(new TuneRequest { Priority = priority }));
        }
        catch (RecorderException e)
        {
            problem = e.Message;
        }
        if (problem != null)
        {
            new NoticeDialog("The priority was not changed", problem) { Owner = owner }.ShowDialog();
        }
    }

    /// <summary>What did not work, or null.</summary>
    public static string? Problem(TuneAnswer answer)
    {
        int asked = answer.Count + answer.Refused;
        return asked == 0 && answer.Kept > 0 ? "Windows, WSL or this tool needs it, so it is left alone."
            : asked == 0 ? "It does not run any more."
            : answer.Refused == 0 ? null
            : $"That was not allowed for {(asked == 1 ? "this process" : $"{answer.Refused} of {asked} processes")}. "
                + "Programs that run as administrator, and some that protect themselves, do not let others change them.";
    }

    private Task<TuneAnswer> TuneAsync(TuneRequest request)
    {
        (request.Group, request.Mode) = (key, mode.Name());
        return recorder.TuneAsync(request);
    }
}
