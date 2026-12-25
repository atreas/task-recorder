using System;
using System.Diagnostics;
using System.IO;
using System.Linq;
using System.Threading;
using System.Threading.Tasks;
using TaskRecorder.Connection;
using TaskRecorder.Model;
using Xunit;

namespace TaskRecorder.Tests;

public sealed class RecorderClientTests : IDisposable
{
    private const string Key = "open sesame";
    private static readonly CancellationToken NoLimit = CancellationToken.None;

    private readonly TemporaryFolder folder = new();
    private readonly FakeServer server = new();
    private readonly RecorderClient client;

    public RecorderClientTests()
    {
        client = new RecorderClient(folder.Path);
        Introduce(Process.GetCurrentProcess().Id, server.Port, Key);
    }

    private string Request => server.Requests.Last();

    public void Dispose()
    {
        client.Dispose();
        server.Dispose();
        folder.Dispose();
    }

    [Fact]
    public async Task Every_request_has_the_key()
    {
        await client.GetStatusAsync(NoLimit);

        Assert.StartsWith("GET /api/status HTTP/1.1\n", Request, StringComparison.Ordinal);
        Assert.Contains($"\nX-Task-Recorder: {Key}\n", Request, StringComparison.Ordinal);
    }

    [Fact]
    public async Task A_table_begins_and_ends_with_whole_steps()
    {
        server.Answer = _ => (200, """{"from":1,"step":2000,"steps":0,"groups":[],"win":[[],[],[],[]]}""");
        TimeRange range = TimeRange.All[1];

        UsageTable table = await client.GetTableAsync(range, GroupMode.Program, end: 10_000_001, NoLimit);

        long from = 10_002_000 - 2000 * range.StepsToRead;
        Assert.StartsWith(
            $"GET /api/table?from={from}&step=2000&steps={range.StepsToRead}&mode=program HTTP/1.1\n",
            Request,
            StringComparison.Ordinal
        );
        Assert.Equal((range, GroupMode.Program), (table.Range, table.Mode));
    }

    [Fact]
    public async Task Names_may_have_any_letters()
    {
        const string Group = "Ubuntu|c:a&b=ü #1";
        server.Answer = _ => (200, """{"from":1,"step":1000,"steps":0,"total":7}""");

        MemberTable members = await client.GetMembersAsync(Tables.Table(5000, 1000, [1, 2]), Group, NoLimit);

        string sent = Request.Split('\n')[0].Split(' ')[1].Split(["&group="], StringSplitOptions.None)[1];
        Assert.Equal(Group, Uri.UnescapeDataString(sent));
        Assert.Equal(7, members.Total);
    }

    [Fact]
    public async Task Threads_are_only_asked_for_if_they_are_wanted()
    {
        var question = new Question(TimeRange.LastMinute, GroupMode.Owner, null, "a", null, Threads: false);
        server.Answer = _ => (200, """{"table":{"last":7000},"now":{"threads":{"end":7000,"length":1000,"loads":[5,100]}}}""");

        await client.GetTickAsync(Tables.Table(5000, 1000, [1, 2]), question, NoLimit);
        Assert.StartsWith("GET /api/live?after=7000&mode=owner&group=a&process= HTTP/1.1\n", Request, StringComparison.Ordinal);

        LiveAnswer answer = await client.GetTickAsync(Tables.Table(5000, 1000, [1, 2]), question with { Threads = true }, NoLimit);
        Assert.StartsWith("GET /api/live?after=7000&mode=owner&group=a&process=&threads=1 HTTP/1.1\n", Request, StringComparison.Ordinal);
        Assert.Equal((6000, 7000, 100), (answer.Now.Threads!.Start, answer.Now.Threads.End, answer.Now.Threads.Loads[1]));

        server.Answer = _ => (200, "[]");
        Assert.Empty(await client.GetThreadsAsync(NoLimit));
        Assert.StartsWith("GET /api/threads HTTP/1.1\n", Request, StringComparison.Ordinal);
    }

    [Fact]
    public async Task What_is_not_changed_is_not_sent()
    {
        await client.ChangeSettingsAsync(new SettingsChange { Autostart = true });
        Assert.EndsWith("\n{\"autostart\":true}", Request, StringComparison.Ordinal);

        await client.ChangeSettingsAsync(new SettingsChange { Settings = new Settings { NetworkMbps = 2.5 } });
        Assert.Contains("\"netMbps\":2.5", Request, StringComparison.Ordinal);
        Assert.DoesNotContain("autostart", Request, StringComparison.Ordinal);
    }

    [Fact]
    public async Task Clearing_says_which_events_were_seen()
    {
        await client.ClearIncidentsAsync(1234);
        Assert.StartsWith("POST /api/clear HTTP/1.1\n", Request, StringComparison.Ordinal);
        Assert.EndsWith("\n{\"until\":1234}", Request, StringComparison.Ordinal);
    }

    [Fact]
    public async Task Stopping_says_exactly_which_processes()
    {
        server.Answer = _ => (200, """{"processes":[{"key":"b","name":"Ben","pid":2,"memory":3}],"kept":1}""");

        StopAnswer answer = await client.StopAsync(
            new StopRequest
            {
                Group = "a",
                Mode = "owner",
                Really = true,
                Agreed = ["b", "c"],
            }
        );

        Assert.EndsWith("""{"agreed":["b","c"],"group":"a","mode":"owner","really":true}""", Request, StringComparison.Ordinal);
        Assert.Equal(("Ben", 1), (answer.Processes.Single().Name, answer.Kept));
    }

    [Fact]
    public async Task A_refusal_becomes_a_sentence()
    {
        server.Answer = _ => (400, "the network speed has to be between 1 and 100000 Mb/s\n");

        RecorderException refusal = await Assert.ThrowsAsync<RecorderException>(() => client.TraceNetworkAsync());

        Assert.Equal("The network speed has to be between 1 and 100000 Mb/s.", refusal.Message);
    }

    [Fact]
    public async Task An_answer_that_makes_no_sense_is_not_shown()
    {
        server.Answer = _ => (200, "<html>");

        RecorderException problem = await Assert.ThrowsAsync<RecorderException>(() => client.GetStatusAsync(NoLimit));

        Assert.Contains("another version", problem.Message, StringComparison.Ordinal);
    }

    [Fact]
    public async Task A_recorder_that_has_started_again_is_found()
    {
        server.Answer = request => request.Contains(Key) ? (200, "{}") : (403, "");
        Introduce(Process.GetCurrentProcess().Id, server.Port, "the old key");
        await Assert.ThrowsAsync<RecorderOfflineException>(() => client.GetStatusAsync(NoLimit));

        Introduce(Process.GetCurrentProcess().Id, server.Port, Key);
        await client.GetStatusAsync(NoLimit);
    }

    [Fact]
    public async Task Without_a_recorder_nobody_is_asked()
    {
        Introduce(pid: int.MaxValue, server.Port, Key); // it has crashed, and someone else may have its port
        await Assert.ThrowsAsync<RecorderOfflineException>(() => client.GetStatusAsync(NoLimit));

        File.WriteAllText(folder.File("connect.json"), "{");
        await Assert.ThrowsAsync<RecorderOfflineException>(() => client.GetStatusAsync(NoLimit));

        File.Delete(folder.File("connect.json"));
        await Assert.ThrowsAsync<RecorderOfflineException>(() => client.GetStatusAsync(NoLimit));

        Assert.Empty(server.Requests);
    }

    [Fact]
    public async Task Who_gives_up_waiting_does_not_hear_that_it_is_offline()
    {
        using var enough = new CancellationTokenSource();
        server.Answer = _ =>
        {
            enough.Cancel();
            Thread.Sleep(50);
            return (200, "{}");
        };

        await Assert.ThrowsAnyAsync<OperationCanceledException>(() => client.GetStatusAsync(enough.Token));
    }

    private void Introduce(int pid, int port, string key) =>
        File.WriteAllText(folder.File("connect.json"), $$"""{"pid":{{pid}},"port":{{port}},"key":"{{key}}"}""");
}
