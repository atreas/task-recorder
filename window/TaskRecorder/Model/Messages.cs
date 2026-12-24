using System.Collections.Generic;
using System.Runtime.Serialization;

namespace TaskRecorder.Model;

// The rest of what the recorder sends and takes. Its side of it is in
// internal/recorder/api.go, live.go and stop.go.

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

    [DataMember(Name = "write")]
    public long Written { get; set; }
}

[DataContract]
public sealed class Adapter
{
    [DataMember(Name = "name")]
    public string Name { get; set; } = "";

    [DataMember(Name = "in")]
    public long Received { get; set; }

    [DataMember(Name = "out")]
    public long Sent { get; set; }
}

[DataContract]
public sealed class Machine
{
    [DataMember(Name = "mhz")]
    public int Megahertz { get; set; }

    [DataMember(Name = "procs")]
    public int Processes { get; set; }

    [DataMember(Name = "threads")]
    public int Threads { get; set; }

    [DataMember(Name = "handles")]
    public int Handles { get; set; }

    [DataMember(Name = "up")]
    public long UpSeconds { get; set; }

    [DataMember(Name = "avail")]
    public long Available { get; set; }

    [DataMember(Name = "commit")]
    public long Committed { get; set; }

    [DataMember(Name = "commitMax")]
    public long CommitLimit { get; set; }

    [DataMember(Name = "disks")]
    public Disk[]? Disks { get; set; }

    [DataMember(Name = "nics")]
    public Adapter[]? Adapters { get; set; }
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

    [DataMember(Name = "io")]
    public long Moved { get; set; }

    [DataMember(Name = "parent")]
    public string? Parent { get; set; }

    [DataMember(Name = "below")]
    public int Children { get; set; }
}

/// <summary>What is only known about the present.</summary>
[DataContract]
public sealed class Present
{
    [DataMember(Name = "machine")]
    public Machine? Machine { get; set; }

    [DataMember(Name = "proc")]
    public RunningProcess? Process { get; set; }

    [DataMember(Name = "cores")]
    public int[]? Threads { get; set; }
}

/// <summary>One tick.</summary>
[DataContract]
public sealed class LiveAnswer
{
    [DataMember(Name = "view")]
    public UsageTable Table { get; set; } = new();

    [DataMember(Name = "members")]
    public MemberTable? Members { get; set; }

    [DataMember(Name = "now")]
    public Present Now { get; set; } = new();
}

[DataContract]
public sealed class Settings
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
    [DataMember(Name = "agents")]
    public string[]? Distros { get; set; }

    [DataMember(Name = "wslUp")]
    public bool WslUp { get; set; }

    [DataMember(Name = "events")]
    public Incident[]? Incidents { get; set; }

    [DataMember(Name = "settings")]
    public Settings Settings { get; set; } = new();

    [DataMember(Name = "autostart")]
    public bool Autostart { get; set; }

    [DataMember(Name = "traced")]
    public bool Traced { get; set; }

    [DataMember(Name = "bytes")]
    public long Bytes { get; set; }

    [DataMember(Name = "oldest")]
    public long Oldest { get; set; }
}

[DataContract]
public sealed class SettingsChange
{
    [DataMember(Name = "settings", EmitDefaultValue = false)]
    public Settings? Settings { get; set; }

    [DataMember(Name = "autostart", EmitDefaultValue = false)]
    public bool? Autostart { get; set; }
}

/// <summary>Asks what stopping a group would stop, or does it for the processes agreed to.</summary>
[DataContract]
public sealed class StopRequest
{
    [DataMember(Name = "key")]
    public string Key { get; set; } = "";

    [DataMember(Name = "mode")]
    public string Mode { get; set; } = "";

    [DataMember(Name = "really")]
    public bool Really { get; set; }

    [DataMember(Name = "keys")]
    public IReadOnlyList<string> Agreed { get; set; } = [];
}

[DataContract]
public sealed class StopItem
{
    [DataMember(Name = "key")]
    public string Key { get; set; } = "";

    [DataMember(Name = "name")]
    public string Name { get; set; } = "";

    [DataMember(Name = "cmd")]
    public string Command { get; set; } = "";

    [DataMember(Name = "pid")]
    public int Pid { get; set; }

    [DataMember(Name = "mb")]
    public long Memory { get; set; }
}

[DataContract]
public sealed class StopAnswer
{
    [DataMember(Name = "procs")]
    public StopItem[] Processes { get; set; } = [];

    /// <summary>The number of processes that must not be stopped.</summary>
    [DataMember(Name = "kept")]
    public int Kept { get; set; }
}

[DataContract]
public sealed class Empty { }
