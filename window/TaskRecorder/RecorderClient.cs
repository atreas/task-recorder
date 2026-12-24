using System;
using System.IO;
using System.Net;
using System.Net.Http;
using System.Runtime.Serialization;
using System.Runtime.Serialization.Json;
using System.Threading.Tasks;

namespace TaskRecorder;

/// <summary>The recorder does not answer.</summary>
public sealed class RecorderOfflineException : Exception
{
    public RecorderOfflineException() { }

    public RecorderOfflineException(string message)
        : base(message) { }

    public RecorderOfflineException(string message, Exception inner)
        : base(message, inner) { }
}

/// <summary>Talks to the recorder over its local API.</summary>
/// <param name="folder">Where the recorder keeps its data, and says how to reach it.</param>
public sealed class RecorderClient(string folder) : IDisposable
{
    private const string KeyHeader = "X-Task-Recorder";

    [DataContract]
    private sealed class Connection
    {
        [DataMember(Name = "port")]
        public string Port { get; set; } = "";

        [DataMember(Name = "key")]
        public string Key { get; set; } = "";
    }

    private static class Json<T>
    {
        public static readonly DataContractJsonSerializer Serializer = new(typeof(T));
    }

    private HttpClient? http;
    private DateTime connected; // when the file was written that http is made from

    public string Folder { get; } = folder;

    public void Dispose() => http?.Dispose();

    public Task<T> GetAsync<T>(string path) => SendAsync<T>(HttpMethod.Get, path, null);

    public Task<TAnswer> PostAsync<TRequest, TAnswer>(string path, TRequest request)
    {
        using var body = new MemoryStream();
        Json<TRequest>.Serializer.WriteObject(body, request);
        return SendAsync<TAnswer>(HttpMethod.Post, path, new ByteArrayContent(body.ToArray()));
    }

    /// <summary>The recorder uses a new port and key each time it starts.</summary>
    private HttpClient Connect()
    {
        string path = Path.Combine(Folder, "connect.json");
        try
        {
            DateTime written = File.GetLastWriteTimeUtc(path);
            if (http != null && written == connected)
            {
                return http;
            }
            using FileStream file = File.OpenRead(path);
            var connection = (Connection)Json<Connection>.Serializer.ReadObject(file);
            http?.Dispose();
            http = new HttpClient(new HttpClientHandler { UseProxy = false })
            {
                BaseAddress = new Uri($"http://127.0.0.1:{connection.Port}/"),
                Timeout = TimeSpan.FromSeconds(30),
            };
            http.DefaultRequestHeaders.Add(KeyHeader, connection.Key);
            connected = written;
            return http;
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException or SerializationException or UriFormatException)
        {
            throw new RecorderOfflineException("The recorder is not running.", e);
        }
    }

    private async Task<T> SendAsync<T>(HttpMethod method, string path, HttpContent? body)
    {
        using var request = new HttpRequestMessage(method, path) { Content = body };
        HttpResponseMessage answer;
        try
        {
            answer = await Connect().SendAsync(request);
        }
        catch (Exception e) when (e is HttpRequestException or TaskCanceledException)
        {
            connected = default;
            throw new RecorderOfflineException("The recorder does not answer.", e);
        }
        using (answer)
        {
            if (answer.StatusCode == HttpStatusCode.Forbidden)
            {
                connected = default;
            }
            if (!answer.IsSuccessStatusCode)
            {
                throw new InvalidOperationException((await answer.Content.ReadAsStringAsync()).Trim());
            }
            using Stream stream = await answer.Content.ReadAsStreamAsync();
            return await Task.Run(() => (T)Json<T>.Serializer.ReadObject(stream)); // it can be a megabyte
        }
    }
}
