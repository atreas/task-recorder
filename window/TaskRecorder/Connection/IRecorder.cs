using System.Threading;
using System.Threading.Tasks;
using TaskRecorder.Model;

namespace TaskRecorder.Connection;

/// <summary>
/// Everything that the window asks of the recorder, which is a program of its
/// own. All of it can end in a <see cref="RecorderException"/>.
/// </summary>
public interface IRecorder
{
    Task<Status> GetStatusAsync(CancellationToken token);

    /// <summary>Reads what everything used.</summary>
    /// <param name="end">The end of the time to read, or null for now.</param>
    Task<UsageTable> GetTableAsync(TimeRange range, GroupMode mode, long? end, CancellationToken token);

    /// <summary>Reads what the processes of one group used, in the same steps as in a table.</summary>
    Task<MemberTable> GetMembersAsync(UsageTable table, string group, CancellationToken token);

    /// <summary>Reads what each thread of the processor did in the last minute, the oldest tick first.</summary>
    Task<ThreadTick[]> GetThreadsAsync(CancellationToken token);

    /// <summary>Waits for a tick that a table does not have yet.</summary>
    Task<LiveAnswer> GetTickAsync(UsageTable table, Question question, CancellationToken token);

    Task ChangeSettingsAsync(SettingsChange change);

    /// <summary>Hides the incidents that began up to a time, for good.</summary>
    Task ClearIncidentsAsync(long until);

    /// <summary>Asks Windows, and so the user, for permission to see network traffic by app.</summary>
    Task TraceNetworkAsync();

    Task<StopAnswer> StopAsync(StopRequest request);

    /// <summary>Asks how the processor is shared out to a group, and may change that first.</summary>
    Task<TuneAnswer> TuneAsync(TuneRequest request);

    /// <summary>Returns the version of a newer release, or null if this is the latest.</summary>
    Task<string?> LookForUpdateAsync();

    /// <summary>Installs the latest release. Soon after that, its setup program closes this window and opens it again.</summary>
    Task UpdateAsync();
}
