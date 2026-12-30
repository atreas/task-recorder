using System.Runtime.Serialization;

namespace TaskRecorder.Model;

// What the recorder sends and takes, besides the tables. Its side of this is in
// internal/recorder: api.go, live.go, settings.go, stop.go, threads.go and tune.go.

[DataContract]
public sealed class Disk
{
    [DataMember(Name = "name")]
    public string Name { get; set; } = "";

    [DataMember(Name = "model")]
    public string? Model { get; set; }

    [DataMember(Name = "ssd")]
    public bool Ssd { get; set; }

    [DataMember(Name = "busy")]
    public int Busy { get; set; }

    [DataMember(Name = "read")]
    public long Read { get; set; }

    [DataMember(Name = "written")]
    public long Written { get; set; }
}

[DataContract]
public sealed class Adapter
{
    [DataMember(Name = "name")]
    public string Name { get; set; } = "";

    [DataMember(Name = "received")]
    public long Received { get; set; }

    [DataMember(Name = "sent")]
    public long Sent { get; set; }
}

/// <summary>A graphics card. Its memory is in MB.</summary>
[DataContract]
public sealed class Gpu
{
    [DataMember(Name = "name")]
    public string Name { get; set; } = "";

    [DataMember(Name = "busy")]
    public int Busy { get; set; }

    [DataMember(Name = "memory")]
    public long Memory { get; set; }

    [DataMember(Name = "installed")]
    public long Installed { get; set; }
}

[DataContract]
public sealed class Machine
{
    [DataMember(Name = "mhz")]
    public int Megahertz { get; set; }

    [DataMember(Name = "processes")]
    public int Processes { get; set; }

    [DataMember(Name = "threads")]
    public int Threads { get; set; }

    [DataMember(Name = "handles")]
    public int Handles { get; set; }

    [DataMember(Name = "up")]
    public long UpSeconds { get; set; }

    [DataMember(Name = "available")]
    public long Available { get; set; }

    [DataMember(Name = "committed")]
    public long Committed { get; set; }

    [DataMember(Name = "commitLimit")]
    public long CommitLimit { get; set; }

    [DataMember(Name = "disks")]
    public Disk[]? Disks { get; set; }

    [DataMember(Name = "adapters")]
    public Adapter[]? Adapters { get; set; }

    [DataMember(Name = "gpus")]
    public Gpu[]? Gpus { get; set; }
}

/// <summary>What only a running process can tell.</summary>
[DataContract]
public sealed class RunningProcess
{
    [DataMember(Name = "key")]
    public string Key { get; set; } = "";

    [DataMember(Name = "threads")]
    public int Threads { get; set; }

    [DataMember(Name = "handles")]
    public int Handles { get; set; }

    [DataMember(Name = "cpu")]
    public long CpuSeconds { get; set; }

    /// <summary>What it has read and written, in MB.</summary>
    [DataMember(Name = "moved")]
    public long Moved { get; set; }

    [DataMember(Name = "parent")]
    public string? Parent { get; set; }

    [DataMember(Name = "children")]
    public int Children { get; set; }
}

/// <summary>What this program itself uses, window included.</summary>
[DataContract]
public sealed class Cost
{
    /// <summary>In percent of one processor thread.</summary>
    [DataMember(Name = "cpu")]
    public double Cpu { get; set; }

    /// <summary>In MB.</summary>
    [DataMember(Name = "memory")]
    public long Memory { get; set; }
}

/// <summary>What each thread of the processor did in one tick.</summary>
[DataContract]
public sealed class ThreadTick
{
    [DataMember(Name = "end")]
    public long End { get; set; }

    [DataMember(Name = "length")]
    public long Length { get; set; }

    /// <summary>In percent.</summary>
    [DataMember(Name = "loads")]
    public int[] Loads { get; set; } = [];

    public long Start => End - Length;
}

/// <summary>What is only known about the present.</summary>
[DataContract]
public sealed class Present
{
    [DataMember(Name = "machine")]
    public Machine? Machine { get; set; }

    [DataMember(Name = "own")]
    public Cost? Own { get; set; }

    [DataMember(Name = "process")]
    public RunningProcess? Process { get; set; }

    [DataMember(Name = "threads")]
    public ThreadTick? Threads { get; set; }
}

/// <summary>One tick.</summary>
[DataContract]
public sealed class LiveAnswer
{
    [DataMember(Name = "table")]
    public UsageTable Table { get; set; } = new();

    [DataMember(Name = "members")]
    public MemberTable? Members { get; set; }

    [DataMember(Name = "now")]
    public Present Now { get; set; } = new();
}

[DataContract]
public sealed record Settings
{
    [DataMember(Name = "warnFree")]
    public bool WarnFree { get; set; }

    [DataMember(Name = "warnFreeGB")]
    public double WarnFreeGB { get; set; }

    [DataMember(Name = "warnGrowth")]
    public bool WarnGrowth { get; set; }

    [DataMember(Name = "warnGrowthGB")]
    public double WarnGrowthGB { get; set; }

    [DataMember(Name = "guard")]
    public bool Guard { get; set; }

    [DataMember(Name = "guardGB")]
    public double GuardGB { get; set; }

    [DataMember(Name = "netMbps")]
    public double NetworkMbps { get; set; }
}

[DataContract]
public sealed class Status
{
    [DataMember(Name = "distros")]
    public string[]? Distros { get; set; }

    [DataMember(Name = "wslUp")]
    public bool WslUp { get; set; }

    [DataMember(Name = "events")]
    public Incident[]? Incidents { get; set; }

    [DataMember(Name = "settings")]
    public Settings Settings { get; set; } = new();

    [DataMember(Name = "autostart")]
    public bool Autostart { get; set; }

    [DataMember(Name = "version")]
    public string? Version { get; set; }

    /// <summary>Whether it installs new releases by itself, or null if this copy cannot.</summary>
    [DataMember(Name = "updates")]
    public bool? Updates { get; set; }

    /// <summary>The new version that is installed as soon as the window is closed, or empty.</summary>
    [DataMember(Name = "waiting")]
    public string? Waiting { get; set; }

    [DataMember(Name = "traced")]
    public bool Traced { get; set; }

    [DataMember(Name = "bytes")]
    public long Bytes { get; set; }

    [DataMember(Name = "oldest")]
    public long Oldest { get; set; }
}

/// <summary>What the user has changed. The rest stays as it is.</summary>
[DataContract]
public sealed class SettingsChange
{
    [DataMember(Name = "settings", EmitDefaultValue = false)]
    public Settings? Settings { get; set; }

    [DataMember(Name = "autostart", EmitDefaultValue = false)]
    public bool? Autostart { get; set; }

    [DataMember(Name = "updates", EmitDefaultValue = false)]
    public bool? Updates { get; set; }
}

/// <summary>Hides the incidents that the user has seen.</summary>
[DataContract]
public sealed class ClearRequest
{
    /// <summary>When the newest of them began.</summary>
    [DataMember(Name = "until")]
    public long Until { get; set; }
}

/// <summary>Asks what stopping a group would stop, or does it for the processes agreed to.</summary>
[DataContract]
public sealed class StopRequest
{
    [DataMember(Name = "group")]
    public string Group { get; set; } = "";

    [DataMember(Name = "mode")]
    public string Mode { get; set; } = "";

    [DataMember(Name = "really")]
    public bool Really { get; set; }

    /// <summary>The keys of the processes that the user has seen in the list. Others stay.</summary>
    [DataMember(Name = "agreed")]
    public string[] Agreed { get; set; } = [];
}

[DataContract]
public sealed class StopItem
{
    [DataMember(Name = "key")]
    public string Key { get; set; } = "";

    [DataMember(Name = "name")]
    public string Name { get; set; } = "";

    [DataMember(Name = "command")]
    public string Command { get; set; } = "";

    [DataMember(Name = "pid")]
    public int Pid { get; set; }

    /// <summary>In MB.</summary>
    [DataMember(Name = "memory")]
    public long Memory { get; set; }
}

[DataContract]
public sealed class StopAnswer
{
    /// <summary>What would be stopped, or what was.</summary>
    [DataMember(Name = "processes")]
    public StopItem[] Processes { get; set; } = [];

    /// <summary>The number of processes in the group that must not be stopped.</summary>
    [DataMember(Name = "kept")]
    public int Kept { get; set; }
}

/// <summary>Asks how the processor is shared out to a group. What is set here is changed first.</summary>
[DataContract]
public sealed class TuneRequest
{
    [DataMember(Name = "group")]
    public string Group { get; set; } = "";

    [DataMember(Name = "mode")]
    public string Mode { get; set; } = "";

    /// <summary>"high", "above", "normal", "below" or "low".</summary>
    [DataMember(Name = "priority", EmitDefaultValue = false)]
    public string? Priority { get; set; }

    /// <summary>The threads of the processor that the group may run on, as bits.</summary>
    [DataMember(Name = "threads", EmitDefaultValue = false)]
    public ulong Threads { get; set; }
}

[DataContract]
public sealed class TuneAnswer
{
    /// <summary>The number of processes that this is about.</summary>
    [DataMember(Name = "count")]
    public int Count { get; set; }

    /// <summary>The number of processes in the group that must not be changed.</summary>
    [DataMember(Name = "kept")]
    public int Kept { get; set; }

    /// <summary>The number of processes that could not be changed, or not even asked.</summary>
    [DataMember(Name = "refused")]
    public int Refused { get; set; }

    /// <summary>Empty if they have different ones.</summary>
    [DataMember(Name = "priority")]
    public string? Priority { get; set; }

    /// <summary>The threads that all of them may run on, as bits.</summary>
    [DataMember(Name = "every")]
    public ulong Every { get; set; }

    /// <summary>The threads that at least one of them may run on.</summary>
    [DataMember(Name = "any")]
    public ulong Any { get; set; }

    /// <summary>The number of threads that the processor has, or 0 if there are too many for the bits.</summary>
    [DataMember(Name = "total")]
    public int Total { get; set; }
}

[DataContract]
public sealed class UpdateRequest
{
    [DataMember(Name = "install")]
    public bool Install { get; set; }
}

[DataContract]
public sealed class UpdateAnswer
{
    /// <summary>The version of a newer release, or empty.</summary>
    [DataMember(Name = "newer")]
    public string? Newer { get; set; }
}

/// <summary>For requests and answers that say nothing.</summary>
[DataContract]
public sealed class Nothing { }
