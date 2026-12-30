using System;
using System.Collections.Generic;
using System.Linq;
using System.Threading;
using System.Threading.Tasks;
using TaskRecorder.Connection;
using TaskRecorder.Model;

namespace TaskRecorder.Tests;

/// <summary>
/// A recorder that does what a test wants. It knows two apps with two processes
/// each. Anna uses more of the CPU, and Ben has more memory.
/// </summary>
internal sealed class FakeRecorder : IRecorder
{
    private const float AnnasCpu = 800;
    private const float BensCpu = 200;

    private TaskCompletionSource<LiveAnswer>? tick;
    private bool offline;

    /// <summary>What it was asked, for example "status", "table owner", "members @win|p:anna" and "tick".</summary>
    public List<string> Asked { get; } = [];

    /// <summary>What it says instead of an answer, or null.</summary>
    public string? Refusal { get; set; }

    /// <summary>Tables only come after this, even if nobody wants them any more.</summary>
    public Task Ready { get; set; } = Task.CompletedTask;

    public Status Status { get; set; } =
        new()
        {
            Settings = new Settings
            {
                WarnFree = true,
                WarnFreeGB = 4,
                NetworkMbps = 100,
            },
        };

    public Func<StopRequest, StopAnswer> Stop { get; set; } = _ => new StopAnswer();

    public Func<TuneRequest, TuneAnswer> Tune { get; set; } = _ => new TuneAnswer();

    /// <summary>The version of a newer release, if there is one.</summary>
    public string? Newer { get; set; }

    public List<SettingsChange> Changes { get; } = [];

    /// <summary>The end of the newest tick.</summary>
    public long Last { get; private set; } = Format.ToUnixMs(DateTime.UtcNow);

    /// <summary>Whether it runs. If it goes away, a request that waits for it fails.</summary>
    public bool Offline
    {
        get => offline;
        set
        {
            offline = value;
            if (value)
            {
                tick?.TrySetException(new RecorderOfflineException("It is gone."));
            }
        }
    }

    public Task<Status> GetStatusAsync(CancellationToken token)
    {
        Answer("status");
        return Task.FromResult(Status);
    }

    public async Task<UsageTable> GetTableAsync(TimeRange range, GroupMode mode, long? end, CancellationToken token)
    {
        Answer($"table {mode.Name()}");
        await Ready;
        long to = end ?? Last;
        float[] cpu = [.. Enumerable.Repeat(AnnasCpu, range.StepsToRead)];
        float[] less = [.. Enumerable.Repeat(BensCpu, range.StepsToRead)];
        UsageTable table = Tables.WithRows(
            to - range.Step * range.StepsToRead,
            range.Step,
            cpu,
            Tables.Row(Tables.Anna, "Anna", cpu),
            Tables.Row(Tables.Ben, "Ben", less, memory: 2000),
            Tables.Row(Tables.Cache, "Cache", less, memory: 500, Group.Wsl)
        );
        (table.Range, table.Mode) = (range, mode);
        return table;
    }

    public Task<MemberTable> GetMembersAsync(UsageTable table, string group, CancellationToken token)
    {
        Answer($"members {group}");
        return Task.FromResult(Tables.Members(table.From, table.Step, [.. Enumerable.Repeat(BensCpu, table.Steps)], "one", "two"));
    }

    public Task<ThreadTick[]> GetThreadsAsync(CancellationToken token)
    {
        Answer("threads");
        return Task.FromResult<ThreadTick[]>([.. Enumerable.Range(0, 60).Select(i => Threads(Last - 1000 * (59 - i)))]);
    }

    public Task<LiveAnswer> GetTickAsync(UsageTable table, Question question, CancellationToken token)
    {
        Answer("tick");
        tick = new TaskCompletionSource<LiveAnswer>(question, TaskCreationOptions.RunContinuationsAsynchronously);
        token.Register(() => tick.TrySetCanceled(token));
        return tick.Task;
    }

    /// <summary>Whether a request waits for a tick.</summary>
    public bool IsAskedForTick => tick is { Task.IsCompleted: false };

    /// <summary>Answers a request that waits for a tick.</summary>
    /// <param name="after">The time since the last one, in ms.</param>
    public void SendTick(long after = 1000)
    {
        Last += after;
        var question = (Question)tick!.Task.AsyncState;
        UsageTable table = Tables.Tick(Last, AnnasCpu);
        (table.Range, table.Mode) = (question.Range, question.Mode);
        MemberTable? members = question.Group == null ? null : Tables.Members(Last - 1000, 1000, [BensCpu], "one", "two");
        var now = new Present { Threads = question.Threads ? Threads(Last) : null };
        tick.SetResult(
            new LiveAnswer
            {
                Table = table,
                Members = members,
                Now = now,
            }
        );
    }

    /// <summary>Two threads, of which only the first does something.</summary>
    private static ThreadTick Threads(long end) =>
        new()
        {
            End = end,
            Length = 1000,
            Loads = [80, 0],
        };

    public Task ChangeSettingsAsync(SettingsChange change)
    {
        Answer("settings");
        Changes.Add(change);
        return Task.CompletedTask;
    }

    public Task ClearIncidentsAsync(long until)
    {
        Answer("clear");
        Status.Incidents = [.. (Status.Incidents ?? []).Where(i => i.Start > until)];
        return Task.CompletedTask;
    }

    public Task TraceNetworkAsync()
    {
        Answer("trace");
        return Task.CompletedTask;
    }

    public Task<StopAnswer> StopAsync(StopRequest request)
    {
        Answer("stop");
        return Task.FromResult(Stop(request));
    }

    public Task<TuneAnswer> TuneAsync(TuneRequest request)
    {
        Answer("tune");
        return Task.FromResult(Tune(request));
    }

    public Task<string?> LookForUpdateAsync()
    {
        Answer("look for update");
        return Task.FromResult(Newer);
    }

    public Task UpdateAsync()
    {
        Answer("update");
        return Task.CompletedTask;
    }

    private void Answer(string request)
    {
        Asked.Add(request);
        if (Offline)
        {
            throw new RecorderOfflineException("It does not run.");
        }
        if (Refusal != null)
        {
            throw new RecorderException(Refusal);
        }
    }
}
