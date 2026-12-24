using System;
using System.IO;
using System.Linq;
using System.Threading.Tasks;
using TaskRecorder.Connection;
using TaskRecorder.Model;
using Xunit;

namespace TaskRecorder.Tests;

[Collection(UiTests.Name)]
public class FeedTests(Ui ui)
{
    private static readonly Question Everything = new(TimeRange.LastMinute, GroupMode.Owner, null, null, null, Threads: false);
    private static readonly TimeSpan Moment = TimeSpan.FromMilliseconds(150);

    private readonly FakeRecorder recorder = new();
    private int starts;

    [Fact]
    public Task It_reads_everything_once_and_then_follows_along() =>
        WithFeedAsync(async feed =>
        {
            Assert.Equal(["status", "table owner", "tick"], recorder.Asked);
            Assert.True(feed.IsCurrent);
            Assert.Null(feed.Tick);

            await TickAsync(feed);

            Assert.Equal(recorder.Last, feed.Table!.Last);
            Assert.Equal(800, feed.Average!.Find(Tables.Anna)!.At(Metric.Cpu, 0));
            Assert.Equal("Anna", feed.Tick!.Find(Tables.Anna)!.Name);
        });

    [Fact]
    public Task Looking_back_and_returning_at_once_reads_nothing_again() =>
        WithFeedAsync(async feed =>
        {
            feed.Ask(Everything with { End = feed.Table!.To });
            await Task.Delay(Moment);
            Assert.Equal(["status", "table owner", "tick"], recorder.Asked);

            feed.Ask(Everything);
            await ui.WaitForAsync("another tick", () => recorder.Asked.Count == 4);
            Assert.Equal("tick", recorder.Asked.Last());
        });

    [Fact]
    public Task Another_app_only_takes_reading_its_processes() =>
        WithFeedAsync(async feed =>
        {
            feed.Ask(Everything with { Group = Tables.Anna });
            await ui.WaitForAsync("its processes", () => feed.Members != null);
            await TickAsync(feed);

            Assert.Equal(["members " + Tables.Anna, "tick"], recorder.Asked.Skip(3).Take(2));
            Assert.Equal(["one", "two"], feed.AverageMembers!.All.Select(m => m.Name));
        });

    [Fact]
    public Task Processes_come_while_looking_back_too() =>
        WithFeedAsync(async feed =>
        {
            feed.Ask(Everything with { End = feed.Table!.To, Group = Tables.Ben });

            await ui.WaitForAsync("the processes", () => feed.Members != null);
        });

    [Fact]
    public Task Who_goes_through_the_list_quickly_only_reads_the_last_app() =>
        WithFeedAsync(async feed =>
        {
            feed.Ask(Everything with { Group = Tables.Anna });
            feed.Ask(Everything with { Group = Tables.Ben });
            await ui.WaitForAsync("the processes", () => feed.Members != null);

            Assert.Equal(["members " + Tables.Ben], recorder.Asked.Where(a => a.StartsWith("members", StringComparison.Ordinal)));
        });

    [Fact]
    public Task The_threads_come_with_their_last_minute() =>
        WithFeedAsync(async feed =>
        {
            feed.Ask(Everything with { Threads = true });
            await ui.WaitForAsync("the threads", () => feed.Threads != null);
            Assert.Equal(60, feed.Threads!.Count);

            await TickAsync(feed);
            Assert.Equal((61, recorder.Last), (feed.Threads.Count, feed.Threads[60].End));
            Assert.Equal(["threads", "tick", "tick"], recorder.Asked.Skip(3));

            feed.Ask(Everything);
            Assert.Null(feed.Threads);
        });

    [Fact]
    public Task The_threads_are_read_again_if_ticks_are_missing() =>
        WithFeedAsync(async feed =>
        {
            TimeRange week = TimeRange.All[TimeRange.All.Count - 1]; // its table goes on in spite of that
            feed.Ask(Everything with { Range = week, Threads = true });
            await ui.WaitForAsync("the threads", () => feed.Threads != null);

            await TickAsync(feed, after: 30_000);
            await TickAsync(feed);

            Assert.Equal((61, recorder.Last), (feed.Threads!.Count, feed.Threads[60].End));
            Assert.Equal(["table owner", "threads", "tick", "threads", "tick"], recorder.Asked.Skip(3).Take(5));
        });

    [Fact]
    public Task An_answer_to_an_earlier_question_is_dropped() =>
        WithFeedAsync(async feed =>
        {
            var ready = new TaskCompletionSource<bool>();
            recorder.Ready = ready.Task;
            feed.Loaded += (_, _) => Assert.Equal(GroupMode.Process, feed.Table!.Mode);

            feed.Ask(Everything with { Mode = GroupMode.Program });
            await ui.WaitForAsync("the first request", () => recorder.Asked.Contains("table program"));
            feed.Ask(Everything with { Mode = GroupMode.Process });
            Assert.False(feed.IsCurrent);
            ready.SetResult(true);

            await ui.WaitForAsync("the new table", () => feed.IsCurrent);
            await Task.Delay(Moment);
        });

    [Fact]
    public Task Missing_ticks_do_not_make_it_read_all_the_time() =>
        WithFeedAsync(async feed =>
        {
            recorder.SendTick(after: 10_000);
            await Task.Delay(Moment);

            Assert.Single(recorder.Asked, a => a == "table owner");
            Assert.Null(feed.Tick);
        });

    [Fact]
    public Task Nothing_is_asked_while_it_pauses() =>
        WithFeedAsync(async feed =>
        {
            feed.Pause();
            await Task.Delay(Moment);
            Assert.Equal(3, recorder.Asked.Count);

            feed.Resume();
            await ui.WaitForAsync("the next request", () => recorder.Asked.Count > 3);
        });

    [Fact]
    public Task The_recorder_is_started_by_itself_only_once() =>
        WithFeedAsync(
            async feed =>
            {
                Assert.Equal(1, starts);

                recorder.Offline = true; // the user has ended it
                await ui.WaitForAsync("noticing that", () => feed.State == RecorderState.Stopped);
                Assert.Equal("It is gone.", feed.Trouble);
                Assert.Equal(1, starts);

                feed.StartRecorder();
                await ui.WaitForAsync("the start", () => feed.State == RecorderState.Starting);
                Assert.Equal(2, starts);
                Assert.Null(feed.Trouble);

                await TickAsync(feed);
                Assert.Equal(RecorderState.Running, feed.State);
            },
            offline: true
        );

    [Fact]
    public Task If_the_recorder_cannot_be_started_the_reason_stays() =>
        ui.RunAsync(async () =>
        {
            recorder.Offline = true;
            using var feed = new Feed(recorder, () => throw new FileNotFoundException("The file is missing."));
            feed.Ask(Everything);

            await ui.WaitForAsync("a second try", () => recorder.Asked.Count > 1);

            Assert.Equal((RecorderState.Stopped, "The file is missing."), (feed.State, feed.Trouble));
        });

    [Fact]
    public Task A_refusal_is_shown() =>
        ui.RunAsync(async () =>
        {
            recorder.Refusal = "Not today.";
            using var feed = new Feed(recorder, () => { });
            feed.Ask(Everything);

            await ui.WaitForAsync("the refusal", () => feed.Trouble == "Not today.");

            Assert.Equal(RecorderState.Running, feed.State);
            Assert.Null(feed.Status);
        });

    [Fact]
    public Task A_window_that_cannot_show_something_does_not_stop_it() =>
        WithFeedAsync(async feed =>
        {
            feed.Updated += (_, _) => throw new NotSupportedException();
            await TickAsync(feed);
            await TickAsync(feed);

            Assert.All(ui.TakeErrors(), e => Assert.IsType<NotSupportedException>(e));
        });

    /// <summary>Runs a test with a feed that is up to date.</summary>
    private Task WithFeedAsync(Func<Feed, Task> test, bool offline = false) =>
        ui.RunAsync(async () =>
        {
            recorder.Offline = offline;
            using var feed = new Feed(recorder, () =>
            {
                starts++;
                recorder.Offline = false;
            });
            feed.Ask(Everything);
            await ui.WaitForAsync("the first request for a tick", () => recorder.IsAskedForTick);
            await test(feed);
        });

    private async Task TickAsync(Feed feed, long after = 1000)
    {
        UsageTable? before = feed.Tick;
        await ui.WaitForAsync("a request for a tick", () => recorder.IsAskedForTick);
        recorder.SendTick(after);
        await ui.WaitForAsync("the tick", () => feed.Tick != before);
    }
}
