using System;
using System.Collections.Generic;
using System.ComponentModel;
using System.Diagnostics;
using System.IO;
using System.Linq;
using System.Runtime.ExceptionServices;
using System.Threading;
using System.Threading.Tasks;
using TaskRecorder.Model;

namespace TaskRecorder.Connection;

public enum RecorderState
{
    Starting,
    Running,
    Stopped,
}

/// <summary>
/// Gets the numbers that the window shows. It reads the visible time once and
/// then follows along one tick at a time. While the window looks back, it only
/// asks for new incidents.
/// </summary>
/// <remarks>
/// Everything runs on the window's thread. A single loop compares what is wanted
/// with what is there, and gets the most important thing that is missing. So
/// nothing is forgotten when a request fails, or when the question changes in
/// the middle of one.
/// </remarks>
/// <param name="recorder">Answers the questions.</param>
/// <param name="startRecorder">Starts it.</param>
public sealed class Feed(IRecorder recorder, Action startRecorder) : IDisposable
{
    private static readonly TimeSpan StatusEvery = TimeSpan.FromSeconds(10);

    /// <summary>Rounding adds up while ticks are merged, and rows that have gone stay in the table.</summary>
    private static readonly TimeSpan TableEvery = TimeSpan.FromMinutes(5);

    /// <summary>How long the recorder may take to start.</summary>
    private static readonly TimeSpan StartTime = TimeSpan.FromSeconds(15);

    /// <summary>Someone who chooses again within this time is still searching.</summary>
    private static readonly TimeSpan Hurry = TimeSpan.FromMilliseconds(400);

    private readonly Stopwatch clock = Stopwatch.StartNew(); // nobody can set it back
    private readonly RecentTicks<UsageTable> recent = new();
    private readonly RecentTicks<MemberTable> recentMembers = new();

    private CancellationTokenSource? loop;
    private bool outdated = true; // the table does not fit the question
    private bool reading; // the table that fits it
    private string? membersOf;
    private bool hurried;
    private bool mayStart = true;
    private TimeSpan chosen;
    private TimeSpan started;
    private TimeSpan tableRead;
    private TimeSpan? statusRead; // null reads it at once

    // ---- the question

    public Question Question { get; private set; } = new(TimeRange.LastMinute, GroupMode.Owner, null, null, null, Threads: false);

    /// <summary>Asks for something else. What there is already is not read again.</summary>
    public void Ask(Question question)
    {
        Question before = Question;
        if (question == before && loop != null)
        {
            return;
        }
        Question = question;
        if (!question.Threads)
        {
            Threads = null;
        }
        if (question.Group != before.Group)
        {
            ForgetMembers();
            hurried = clock.Elapsed - chosen < Hurry;
            chosen = clock.Elapsed;
        }
        bool sameTable = (question.Range, question.Mode, question.End) == (before.Range, before.Mode, before.End);
        if (sameTable && reading)
        {
            return; // the loop gets the rest afterwards
        }
        outdated |= !sameTable && !IsAnsweredBy(Table);
        Restart();
    }

    /// <summary>Reads everything again.</summary>
    public void Refresh()
    {
        outdated = true;
        statusRead = null;
        Restart();
    }

    /// <summary>Asks for nothing, until <see cref="Resume"/>.</summary>
    public void Pause()
    {
        loop?.Cancel();
        loop?.Dispose();
        loop = null;
        reading = false;
    }

    public void Resume()
    {
        if (loop == null)
        {
            outdated |= !IsAnsweredBy(Table);
            Restart();
        }
    }

    /// <summary>
    /// Starts the recorder, which the window does by itself only once, when it is
    /// opened. If the user ends the recorder later on, it should stay that way.
    /// </summary>
    public void StartRecorder()
    {
        mayStart = true;
        Restart();
    }

    public void Dispose() => Pause();

    // ---- the answers

    public RecorderState State { get; private set; }

    /// <summary>What is wrong, or null.</summary>
    public string? Trouble { get; private set; }

    /// <summary>Null until it is known.</summary>
    public Status? Status { get; private set; }

    /// <summary>The whole visible time.</summary>
    public UsageTable? Table { get; private set; }

    /// <summary>Whether <see cref="Table"/> fits the question, and not an earlier one.</summary>
    public bool IsCurrent => Table != null && !outdated;

    /// <summary>The newest tick, if there is one.</summary>
    public UsageTable? Tick { get; private set; }

    /// <summary>The average of the last seconds, if there is a tick.</summary>
    public UsageTable? Average { get; private set; }

    /// <summary>The processes of the group, in the same steps as in <see cref="Table"/>, or null until they are known.</summary>
    public MemberTable? Members { get; private set; }

    public MemberTable? AverageMembers { get; private set; }

    /// <summary>What is only known about the present.</summary>
    public Present? Now { get; private set; }

    /// <summary>
    /// What each thread of the processor did in the last minute, the oldest tick
    /// first. Null until it is known, or if nobody wants to.
    /// </summary>
    public IReadOnlyList<ThreadTick>? Threads { get; private set; }

    /// <summary>There is a new table, or new processes.</summary>
    public event EventHandler? Loaded;

    /// <summary>There is a new tick in the tables, or something else has changed.</summary>
    public event EventHandler? Updated;

    // ---- the loop

    private void Restart()
    {
        Pause();
        loop = new CancellationTokenSource();
        _ = RunAsync(loop.Token);
    }

    private async Task RunAsync(CancellationToken token)
    {
        await Task.Yield(); // whoever asks may have more to ask
        TimeSpan pause = TimeSpan.Zero;
        while (!token.IsCancellationRequested)
        {
            try
            {
                await Task.Delay(pause, token);
                pause = TimeSpan.Zero;
                await GetNextAsync(token);
                mayStart = false;
                Report(RecorderState.Running, trouble: null);
            }
            catch (Exception) when (token.IsCancellationRequested)
            {
                return;
            }
            catch (RecorderOfflineException e)
            {
                CareForRecorder(e.Message);
                pause = TimeSpan.FromSeconds(State == RecorderState.Starting ? .3 : 2);
            }
            catch (RecorderException e)
            {
                Report(RecorderState.Running, e.Message);
                pause = TimeSpan.FromSeconds(5);
            }
            catch (Exception e)
            {
                var mistake = ExceptionDispatchInfo.Capture(e);
                Post(mistake.Throw); // of this program, which has its own way to report that
                pause = TimeSpan.FromSeconds(5);
            }
        }
    }

    /// <summary>Gets the most important thing that is missing, or waits for something new.</summary>
    private async Task GetNextAsync(CancellationToken token)
    {
        bool live = Question.End == null;
        TimeSpan statusAge = clock.Elapsed - statusRead ?? TimeSpan.MaxValue;
        if (statusAge >= StatusEvery)
        {
            await ReadStatusAsync(token);
        }
        else if (!IsCurrent || (live && clock.Elapsed - tableRead > TableEvery))
        {
            await ReadTableAsync(token);
        }
        else if (Question.Group is { } group && group != membersOf)
        {
            await ReadMembersAsync(group, token);
        }
        else if (live && Question.Threads && Threads == null)
        {
            await ReadThreadsAsync(token);
        }
        else if (live)
        {
            await FollowAsync(token);
        }
        else
        {
            await Task.Delay(StatusEvery - statusAge, token);
        }
    }

    private void CareForRecorder(string reason)
    {
        if (mayStart)
        {
            mayStart = false;
            started = clock.Elapsed;
            Report(RecorderState.Starting, trouble: null);
            try
            {
                startRecorder();
            }
            catch (Exception e) when (e is IOException or Win32Exception)
            {
                Report(RecorderState.Stopped, e.Message);
            }
        }
        else if (State == RecorderState.Running || (State == RecorderState.Starting && clock.Elapsed - started > StartTime))
        {
            Report(RecorderState.Stopped, reason);
        }
    }

    private void Report(RecorderState state, string? trouble)
    {
        if (state != State || trouble != Trouble)
        {
            (State, Trouble) = (state, trouble);
            Raise(Updated);
        }
    }

    /// <summary>If the window fails to show something, that must not end the loop.</summary>
    private void Raise(EventHandler? what) => Post(() => what?.Invoke(this, EventArgs.Empty));

    private static void Post(Action action) => SynchronizationContext.Current.Post(_ => action(), null);

    // ---- what it gets

    private async Task ReadStatusAsync(CancellationToken token)
    {
        Status status = await recorder.GetStatusAsync(token);
        token.ThrowIfCancellationRequested();
        Status = status;
        statusRead = clock.Elapsed;
        Raise(Updated);
    }

    private async Task ReadTableAsync(CancellationToken token)
    {
        Question question = Question;
        reading = true;
        UsageTable table;
        MemberTable? members;
        try
        {
            table = await recorder.GetTableAsync(question.Range, question.Mode, question.End, token);
            token.ThrowIfCancellationRequested();
            question = Question; // another group may be wanted by now
            members = question.Group == null ? null : await recorder.GetMembersAsync(table, question.Group, token);
            token.ThrowIfCancellationRequested();
        }
        finally
        {
            reading &= token.IsCancellationRequested; // then it belongs to the next loop
        }
        if (!GoesOn(table))
        {
            recent.Clear();
            recentMembers.Clear();
            Tick = Average = null;
            AverageMembers = null;
            Now = null;
            Threads = null;
        }
        Table = table;
        outdated = false;
        tableRead = clock.Elapsed;
        if (question.Group == Question.Group)
        {
            (Members, membersOf) = (members, question.Group);
        }
        Raise(Loaded);
    }

    private async Task ReadMembersAsync(string group, CancellationToken token)
    {
        if (hurried)
        {
            await Task.Delay(Hurry, token);
        }
        hurried = false;
        MemberTable members = await recorder.GetMembersAsync(Table!, group, token);
        token.ThrowIfCancellationRequested();
        (Members, membersOf) = (members, group);
        Raise(Loaded);
    }

    private async Task ReadThreadsAsync(CancellationToken token)
    {
        ThreadTick[] threads = await recorder.GetThreadsAsync(token);
        token.ThrowIfCancellationRequested();
        Threads = threads;
        Raise(Updated);
    }

    /// <summary>Adds the next tick. Nothing else changes the tables, so their steps stay the same.</summary>
    private async Task FollowAsync(CancellationToken token)
    {
        LiveAnswer answer = await recorder.GetTickAsync(Table!, Question, token);
        token.ThrowIfCancellationRequested();
        MemberTable? members = Members == null ? null : answer.Members;
        if (!Table!.Merge(answer.Table) || (members != null && !Members!.Merge(members)))
        {
            if (clock.Elapsed - tableRead < TimeSpan.FromSeconds(10))
            {
                await Task.Delay(TimeSpan.FromSeconds(5), token); // the recorder is too busy to keep up
            }
            outdated = true;
            return;
        }
        Now = answer.Now;
        Tick = answer.Table;
        recent.Add(Tick);
        Average = UsageTable.Average(recent.All);
        if (members != null)
        {
            recentMembers.Add(members);
            AverageMembers = MemberTable.Average(recentMembers.All);
        }
        FollowThreads(Now.Threads);
        Raise(Updated);
    }

    /// <summary>Adds what the threads did in the next tick. If one is missing in between, all are read again.</summary>
    private void FollowThreads(ThreadTick? next)
    {
        if (Threads is not { } known || next == null || (known.Count > 0 && known[known.Count - 1].End == next.End))
        {
            return;
        }
        long oldest = next.End - TimeRange.LastMinute.Step * TimeRange.LastMinute.StepsToRead;
        bool goesOn = known.Count == 0 || GoesOn(known[known.Count - 1].End, next.End);
        Threads = goesOn ? [.. known.Where(t => t.End > oldest), next] : null;
    }

    private void ForgetMembers()
    {
        Members = AverageMembers = null;
        membersOf = null;
        recentMembers.Clear();
    }

    // ---- what still fits

    /// <summary>Whether a table that was read for another question, or a while ago, answers this one.</summary>
    private bool IsAnsweredBy(UsageTable? table) =>
        table != null
        && table.Range == Question.Range
        && table.Mode == Question.Mode
        && (Question.End is long end ? end == table.To : table.IsFresh(Format.ToUnixMs(DateTime.UtcNow)));

    /// <summary>Whether the ticks of the last seconds belong to a new table as well.</summary>
    private bool GoesOn(UsageTable table) => Tick != null && Tick.Mode == table.Mode && GoesOn(Tick.Last, table.Last);

    /// <summary>Whether two times are so close that nothing much can be missing between them.</summary>
    private static bool GoesOn(long last, long next)
    {
        const long Gap = 3000;
        return Math.Abs(next - last) < Gap;
    }
}
