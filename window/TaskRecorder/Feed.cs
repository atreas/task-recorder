using System;
using System.Collections.Generic;
using System.Linq;
using System.Threading;
using System.Threading.Tasks;
using TaskRecorder.Model;

namespace TaskRecorder;

/// <summary>
/// Gets the numbers that the window shows. It reads the visible time once and
/// then follows along one tick at a time. While the window looks back, it only
/// asks for new incidents.
/// </summary>
/// <remarks>
/// Everything runs on the window's thread. A new question cancels the reading
/// that is going on, so answers always belong to the current question.
/// </remarks>
public sealed class Feed(RecorderClient client, Action startRecorder) : IDisposable
{
    private static readonly TimeSpan StatusEvery = TimeSpan.FromSeconds(10);
    private static readonly TimeSpan StatusEveryWhileLookingBack = TimeSpan.FromSeconds(15);

    /// <summary>Rounding adds up while ticks are merged, and old groups never go.</summary>
    private static readonly TimeSpan ReadAgainAfter = TimeSpan.FromMinutes(5);

    private readonly RecentTicks<UsageTable> recent = new();
    private readonly RecentTicks<MemberTable> recentMembers = new();
    private CancellationTokenSource current = new();
    private GroupMode recentMode;
    private string? membersOf;
    private bool startTried;

    // ---- the question

    public TimeRange Range { get; set; } = TimeRange.All[0];

    public GroupMode Mode { get; set; }

    /// <summary>The end of the visible time, or null to follow the present.</summary>
    public long? End { get; set; }

    /// <summary>The group whose processes are wanted.</summary>
    public string? Key { get; private set; }

    /// <summary>The process whose details are wanted.</summary>
    public string? Process { get; set; }

    /// <summary>Whether the load of every processor thread is wanted.</summary>
    public bool Threads { get; set; }

    // ---- the answers

    public Status Status { get; private set; } = new();

    /// <summary>The whole visible time.</summary>
    public UsageTable? Table { get; private set; }

    /// <summary>The newest tick, or null while looking back.</summary>
    public UsageTable? Tick { get; private set; }

    /// <summary>The average of the last seconds, if there is a tick.</summary>
    public UsageTable? Average { get; private set; }

    /// <summary>The processes of <see cref="Key"/> over the whole visible time.</summary>
    public MemberTable? Members { get; private set; }

    public MemberTable? AverageMembers { get; private set; }

    /// <summary>What is only known about the present.</summary>
    public Present? Now { get; private set; }

    // ---- what happens

    /// <summary>There is a new table, or new processes in it.</summary>
    public event EventHandler? Loaded;

    /// <summary>A tick was added to the tables.</summary>
    public event EventHandler? Ticked;

    public event EventHandler? StatusChanged;

    /// <summary>Something is wrong; an empty text says that it no longer is.</summary>
    public event EventHandler<string>? Trouble;

    public event EventHandler? Starting;

    /// <summary>Reads everything again, after a change of the question.</summary>
    public void Restart() => _ = RunAsync(read: true, NewQuestion());

    /// <summary>Keeps what there is, and stops following the present.</summary>
    public void Freeze() => _ = RunAsync(read: false, NewQuestion());

    public void Pause() => NewQuestion();

    public void Dispose()
    {
        current.Cancel();
        current.Dispose();
    }

    /// <summary>Asks for the processes of another group.</summary>
    public void Choose(string? key)
    {
        Key = key;
        Process = null;
        if (membersOf != key)
        {
            ForgetMembers();
        }
        _ = LoadMembersAsync(current.Token);
    }

    public async Task RefreshStatusAsync()
    {
        CancellationToken token = current.Token;
        Status = await AskAsync<Status>("api/status", token);
        StatusChanged?.Invoke(this, EventArgs.Empty);
    }

    private CancellationToken NewQuestion()
    {
        current.Cancel();
        current.Dispose();
        current = new CancellationTokenSource();
        return current.Token;
    }

    private async Task<T> AskAsync<T>(string path, CancellationToken token)
    {
        T answer = await client.GetAsync<T>(path);
        token.ThrowIfCancellationRequested();
        return answer;
    }

    private async Task RunAsync(bool read, CancellationToken token)
    {
        TimeSpan pause = TimeSpan.Zero;
        while (!token.IsCancellationRequested)
        {
            try
            {
                await Task.Delay(pause, token);
                pause = TimeSpan.Zero;
                if (read)
                {
                    await ReadAsync(token);
                }
                if (read && End == null)
                {
                    await FollowAsync(token);
                }
                else
                {
                    read = false;
                    await Task.Delay(StatusEveryWhileLookingBack, token);
                    await RefreshStatusAsync();
                }
            }
            catch (Exception) when (token.IsCancellationRequested)
            {
                return;
            }
            catch (RecorderOfflineException) when (!read)
            {
                // The picture stands still anyway.
            }
            catch (RecorderOfflineException)
            {
                pause = TimeSpan.FromSeconds(2);
                StartRecorder();
            }
            catch (Exception e)
            {
                pause = TimeSpan.FromSeconds(5);
                Trouble?.Invoke(this, e.Message);
            }
        }
    }

    private void StartRecorder()
    {
        if (startTried)
        {
            Trouble?.Invoke(this, "The recorder is not running. Trying again.");
            return;
        }
        startTried = true;
        Starting?.Invoke(this, EventArgs.Empty);
        try
        {
            startRecorder();
        }
        catch (Exception e) when (e is System.IO.IOException or System.ComponentModel.Win32Exception)
        {
            Trouble?.Invoke(this, e.Message);
        }
    }

    private async Task ReadAsync(CancellationToken token)
    {
        long step = Range.Step;
        long end = End ?? Format.ToUnixMs(DateTime.UtcNow);
        long to = (end + step - 1) / step * step;
        Status status = await AskAsync<Status>("api/status", token);
        UsageTable table = await AskAsync<UsageTable>(
            $"api/view?from={to - step * Range.StepsToRead}&step={step}&n={Range.StepsToRead}&mode={Mode.Name()}",
            token
        );
        Status = status;
        Table = table.Prepare();
        if (End != null || recentMode != Mode || recent.All.Count == 0 || TooOld(recent.All[recent.All.Count - 1], table))
        {
            recent.Clear();
            Tick = Average = null;
            Now = null;
        }
        recentMode = Mode;
        ForgetMembers();
        startTried = false;
        Trouble?.Invoke(this, "");
        Loaded?.Invoke(this, EventArgs.Empty);
        _ = LoadMembersAsync(token);
    }

    private static bool TooOld(UsageTable tick, UsageTable table)
    {
        const long Gap = 3000;
        return Math.Abs(table.Last - tick.Last) > Gap;
    }

    /// <summary>Whether a tick is missing between what there is and the next one.</summary>
    private static bool LeavesHole(Series soFar, Series next)
    {
        const long Late = 500; // a tick is about a second
        return soFar.Last != 0 && next.Last - next.Step > soFar.Last + Late;
    }

    /// <summary>Adds ticks, until the table has to be read again.</summary>
    private async Task FollowAsync(CancellationToken token)
    {
        DateTime read = DateTime.UtcNow;
        DateTime asked = read;
        while (DateTime.UtcNow - read < ReadAgainAfter && Table is { } table)
        {
            string key = HasMembers(Key) ? Key! : "";
            string path =
                $"api/live?after={table.Last}&mode={Mode.Name()}&key={Uri.EscapeDataString(key)}&proc={Uri.EscapeDataString(Process ?? "")}{(Threads ? "&cores=1" : "")}";
            LiveAnswer answer = await AskAsync<LiveAnswer>(path, token);
            UsageTable tick = answer.Table;
            if (LeavesHole(table, tick) || !table.Merge(tick))
            {
                return;
            }
            Tick = tick;
            Now = answer.Now;
            recent.Add(tick);
            Average = UsageTable.Average(recent.All);
            Take(answer.Members, key, token);
            if (DateTime.UtcNow - asked > StatusEvery)
            {
                asked = DateTime.UtcNow;
                await RefreshStatusAsync();
            }
            Ticked?.Invoke(this, EventArgs.Empty);
        }
    }

    // ---- the processes of one group

    private static bool HasMembers(string? key) => key != null && new Group { Key = key }.HasProcesses;

    private void ForgetMembers()
    {
        Members = AverageMembers = null;
        membersOf = null;
        recentMembers.Clear();
    }

    private void Take(MemberTable? tick, string key, CancellationToken token)
    {
        AverageMembers = null;
        if (tick == null || Members == null || membersOf != key)
        {
            return;
        }
        if (LeavesHole(Members, tick) || !Members.Merge(tick))
        {
            _ = LoadMembersAsync(token);
            return;
        }
        recentMembers.Add(tick);
        AverageMembers = MemberTable.Average(recentMembers.All);
    }

    private async Task LoadMembersAsync(CancellationToken token)
    {
        string? key = Key;
        if (!HasMembers(key) || Table is not { } table)
        {
            return;
        }
        try
        {
            string path =
                $"api/view?from={table.From}&step={table.Step}&n={table.Steps}&mode={Mode.Name()}&key={Uri.EscapeDataString(key)}";
            MemberTable members = await AskAsync<MemberTable>(path, token);
            if (key != Key)
            {
                return;
            }
            ForgetMembers();
            Members = members.Prepare();
            membersOf = key;
            Loaded?.Invoke(this, EventArgs.Empty);
        }
        catch (Exception e) when (e is RecorderOfflineException or OperationCanceledException or InvalidOperationException)
        {
            // Following the ticks runs into the same, and deals with it.
        }
    }
}
