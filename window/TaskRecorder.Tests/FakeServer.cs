using System;
using System.Collections.Concurrent;
using System.Globalization;
using System.IO;
using System.Net;
using System.Net.Sockets;
using System.Text;
using System.Threading.Tasks;

namespace TaskRecorder.Tests;

/// <summary>A web server that is just good enough for one request per connection.</summary>
internal sealed class FakeServer : IDisposable
{
    private readonly TcpListener listener = new(IPAddress.Loopback, 0);

    public FakeServer()
    {
        listener.Start();
        _ = ServeAsync();
    }

    public int Port => ((IPEndPoint)listener.LocalEndpoint).Port;

    /// <summary>What it was asked: the first line, the headers and the body.</summary>
    public ConcurrentQueue<string> Requests { get; } = new();

    /// <summary>Makes the status and the body of an answer from a request.</summary>
    public Func<string, (int Status, string Body)> Answer { get; set; } = _ => (200, "{}");

    public void Dispose() => listener.Stop();

    private async Task ServeAsync()
    {
        while (true)
        {
            TcpClient client;
            try
            {
                client = await listener.AcceptTcpClientAsync().ConfigureAwait(false);
            }
            catch (Exception e) when (e is ObjectDisposedException or SocketException)
            {
                return; // the test is over
            }
            using (client)
            {
                await AnswerAsync(client.GetStream()).ConfigureAwait(false);
            }
        }
    }

    private async Task AnswerAsync(NetworkStream stream)
    {
        using var reader = new StreamReader(stream, Encoding.UTF8, detectEncodingFromByteOrderMarks: false, 1024, leaveOpen: true);
        var request = new StringBuilder();
        int length = 0;
        while (await reader.ReadLineAsync().ConfigureAwait(false) is { Length: > 0 } line)
        {
            const string Length = "Content-Length: ";
            request.Append(line).Append('\n');
            if (line.StartsWith(Length, StringComparison.OrdinalIgnoreCase))
            {
                length = int.Parse(line.Substring(Length.Length), CultureInfo.InvariantCulture);
            }
        }
        if (length > 0) // reading nothing would wait for more
        {
            var body = new char[length];
            await reader.ReadBlockAsync(body, 0, length).ConfigureAwait(false);
            request.Append('\n').Append(body);
        }
        Requests.Enqueue(request.ToString());

        (int status, string answer) = Answer(request.ToString());
        byte[] bytes = Encoding.UTF8.GetBytes(answer);
        byte[] head = Encoding.ASCII.GetBytes($"HTTP/1.1 {status} OK\r\nContent-Length: {bytes.Length}\r\nConnection: close\r\n\r\n");
        await stream.WriteAsync(head, 0, head.Length).ConfigureAwait(false);
        await stream.WriteAsync(bytes, 0, bytes.Length).ConfigureAwait(false);
    }
}
