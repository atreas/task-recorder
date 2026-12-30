using System;
using System.Diagnostics;
using System.IO;
using System.Net;
using System.Net.Http;
using System.Runtime.Serialization;
using System.Runtime.Serialization.Json;
using System.Threading;
using System.Threading.Tasks;
using TaskRecorder.Model;

namespace TaskRecorder.Connection;

/// <summary>Talks to the recorder over its local API.</summary>
/// <param name="folder">Where the recorder keeps its data, and says how to reach it.</param>
public sealed class RecorderClient(string folder) : IRecorder, IDisposable
{
    private const string KeyHeader = "X-Task-Recorder";
    private static readonly TimeSpan Patience = TimeSpan.FromSeconds(30);
    private static readonly TimeSpan PatienceWithInternet = TimeSpan.FromMinutes(11); // the recorder gives up a little earlier

    [DataContract]
    private sealed class Address
    {
        [DataMember(Name = "pid")]
        public int Pid { get; set; }

        [DataMember(Name = "port")]
        public int Port { get; set; }

        [DataMember(Name = "key")]
        public string Key { get; set; } = "";
    }

    private static class Json<T>
    {
        public static readonly DataContractJsonSerializer Serializer = new(typeof(T));
    }

    private readonly string file = Path.Combine(folder, "connect.json");
    private HttpClient? http;
    private DateTime written; // the time of the file that http is made from

    public void Dispose() => http?.Dispose();

    public Task<Status> GetStatusAsync(CancellationToken token) => GetAsync<Status>("api/status", token);

    public async Task<UsageTable> GetTableAsync(TimeRange range, GroupMode mode, long? end, CancellationToken token)
    {
        long step = range.Step;
        long to = ((end ?? Format.ToUnixMs(DateTime.UtcNow)) + step - 1) / step * step;
        long from = to - step * range.StepsToRead;
        UsageTable table = await GetAsync<UsageTable>($"api/table?{Span(from, step, range.StepsToRead, mode)}", token);
        (table.Range, table.Mode) = (range, mode);
        return table;
    }

    public Task<MemberTable> GetMembersAsync(UsageTable table, string group, CancellationToken token) =>
        GetAsync<MemberTable>(
            $"api/members?{Span(table.From, table.Step, table.Steps, table.Mode)}&group={Uri.EscapeDataString(group)}",
            token
        );

    public Task<ThreadTick[]> GetThreadsAsync(CancellationToken token) => GetAsync<ThreadTick[]>("api/threads", token);

    public async Task<LiveAnswer> GetTickAsync(UsageTable table, Question question, CancellationToken token)
    {
        string path =
            $"api/live?after={table.Last}&mode={table.Mode.Name()}"
            + $"&group={Uri.EscapeDataString(question.Group ?? "")}&process={Uri.EscapeDataString(question.Process ?? "")}"
            + (question.Threads ? "&threads=1" : "");
        LiveAnswer answer = await GetAsync<LiveAnswer>(path, token);
        (answer.Table.Range, answer.Table.Mode) = (table.Range, table.Mode);
        return answer;
    }

    public Task ChangeSettingsAsync(SettingsChange change) => PostAsync<SettingsChange, Nothing>("api/settings", change, Patience);

    public Task ClearIncidentsAsync(long until) =>
        PostAsync<ClearRequest, Nothing>("api/clear", new ClearRequest { Until = until }, Patience);

    public Task TraceNetworkAsync() => PostAsync<Nothing, Nothing>("api/trace", new Nothing(), Timeout.InfiniteTimeSpan); // people take their time

    public Task<StopAnswer> StopAsync(StopRequest request) => PostAsync<StopRequest, StopAnswer>("api/stop", request, Patience);

    public Task<TuneAnswer> TuneAsync(TuneRequest request) => PostAsync<TuneRequest, TuneAnswer>("api/tune", request, Patience);

    public async Task<string?> LookForUpdateAsync()
    {
        UpdateAnswer answer = await PostAsync<UpdateRequest, UpdateAnswer>("api/update", new UpdateRequest(), PatienceWithInternet);
        return string.IsNullOrEmpty(answer.Newer) ? null : answer.Newer;
    }

    public Task UpdateAsync() =>
        PostAsync<UpdateRequest, UpdateAnswer>("api/update", new UpdateRequest { Install = true }, PatienceWithInternet);

    private static string Span(long from, long step, int steps, GroupMode mode) =>
        $"from={from}&step={step}&steps={steps}&mode={mode.Name()}";

    private Task<T> GetAsync<T>(string path, CancellationToken token) => SendAsync<T>(HttpMethod.Get, path, null, Patience, token);

    private Task<TAnswer> PostAsync<TRequest, TAnswer>(string path, TRequest request, TimeSpan patience)
    {
        using var body = new MemoryStream();
        Json<TRequest>.Serializer.WriteObject(body, request);
        return SendAsync<TAnswer>(HttpMethod.Post, path, new ByteArrayContent(body.ToArray()), patience, CancellationToken.None);
    }

    /// <summary>The recorder uses a new port and key each time it starts.</summary>
    private HttpClient Connect()
    {
        try
        {
            DateTime time = File.GetLastWriteTimeUtc(file);
            if (http != null && time == written)
            {
                return http;
            }
            // Whoever only reads the file must not keep the recorder from replacing it.
            using var stream = new FileStream(file, FileMode.Open, FileAccess.Read, FileShare.ReadWrite | FileShare.Delete);
            var address = (Address)Json<Address>.Serializer.ReadObject(stream);
            // After a crash the file is still there, and the port may belong to another program by now.
            using var recorder = Process.GetProcessById(address.Pid);
            http?.Dispose();
            http = new HttpClient(new HttpClientHandler { UseProxy = false, AllowAutoRedirect = false })
            {
                BaseAddress = new Uri($"http://127.0.0.1:{address.Port}/"),
                Timeout = Timeout.InfiniteTimeSpan, // each request has its own
            };
            http.DefaultRequestHeaders.Add(KeyHeader, address.Key);
            written = time;
            return http;
        }
        catch (Exception e)
            when (e is IOException or UnauthorizedAccessException or SerializationException or ArgumentException or UriFormatException)
        {
            throw new RecorderOfflineException("The recorder is not running.", e);
        }
    }

    private async Task<T> SendAsync<T>(HttpMethod method, string path, HttpContent? body, TimeSpan patience, CancellationToken token)
    {
        using var limit = CancellationTokenSource.CreateLinkedTokenSource(token);
        limit.CancelAfter(patience);
        using var request = new HttpRequestMessage(method, path) { Content = body };
        HttpResponseMessage answer;
        try
        {
            answer = await Connect().SendAsync(request, limit.Token);
        }
        catch (Exception e) when (e is HttpRequestException or OperationCanceledException)
        {
            token.ThrowIfCancellationRequested();
            throw Lost(e);
        }
        using (answer)
        {
            if (answer.StatusCode == HttpStatusCode.Forbidden) // it is not ours, or has just started again
            {
                throw Lost(null);
            }
            if (!answer.IsSuccessStatusCode)
            {
                const int Enough = 300;
                string reason = (await answer.Content.ReadAsStringAsync()).Trim();
                throw new RecorderException(Format.Sentence(Format.Shorten(reason, Enough)));
            }
            using Stream stream = await answer.Content.ReadAsStreamAsync();
            try
            {
                return await Task.Run(() => (T)Json<T>.Serializer.ReadObject(stream), token); // it can be a megabyte
            }
            catch (SerializationException e)
            {
                throw new RecorderException("The recorder's answer makes no sense. Is it of another version?", e);
            }
        }
    }

    private RecorderOfflineException Lost(Exception? reason)
    {
        written = default; // read the file again
        return new RecorderOfflineException("The recorder does not answer.", reason);
    }
}
