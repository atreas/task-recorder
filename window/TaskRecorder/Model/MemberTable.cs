using System.Collections.Generic;
using System.Runtime.Serialization;

namespace TaskRecorder.Model;

/// <summary>What the processes of one group used.</summary>
[DataContract]
public sealed class MemberTable : GroupSeries<Member>
{
    [DataMember(Name = "total")]
    public int Total { get; set; }

    [DataMember(Name = "procs")]
    private Member[]? processes;

    /// <summary>Has to be called once after reading it.</summary>
    public MemberTable Prepare()
    {
        Hold(processes ?? []);
        processes = null;
        MeasureCover(i => From + Step * i < Last);
        return this;
    }

    /// <summary>Takes in a tick. False if the span has to be read again.</summary>
    public bool Merge(MemberTable tick)
    {
        tick.Hold(tick.processes ?? []);
        tick.processes = null;
        if (tick.Last <= Last)
        {
            return true;
        }
        if (!Introduce(tick))
        {
            return false;
        }
        foreach ((int step, float share) in MakeRoom(tick.Last, tick.Step, SlideGroups))
        {
            MixGroups(tick, step, share);
        }
        foreach (Member member in All)
        {
            member.Live = tick.Find(member.Key)?.Live ?? false;
        }
        Last = tick.Last;
        return true;
    }

    public static MemberTable Average(IReadOnlyList<MemberTable> ticks)
    {
        MemberTable newest = ticks[ticks.Count - 1];
        var average = new MemberTable
        {
            From = newest.From,
            Step = newest.Step,
            Steps = 1,
            Last = newest.Last,
            Total = newest.Total,
        };
        average.Hold(GroupSeries<Member>.Average(ticks));
        foreach (Member member in average.All)
        {
            member.Live = newest.Find(member.Key)?.Live ?? false;
        }
        return average;
    }
}
