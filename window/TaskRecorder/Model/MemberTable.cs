using System.Collections.Generic;
using System.Runtime.Serialization;

namespace TaskRecorder.Model;

/// <summary>What the processes of one group used.</summary>
[DataContract]
public sealed class MemberTable : GroupSeries<Member>
{
    /// <summary>The number of processes, also of those that are too small for a row.</summary>
    [DataMember(Name = "total")]
    public int Total { get; set; }

    [DataMember(Name = "processes")]
    private Member[]? processes;

    [OnDeserialized]
    private void Prepare(StreamingContext context)
    {
        Hold(processes ?? []);
        processes = null;
        MeasureCover(i => From + Step * i < Last);
    }

    /// <summary>Takes in a tick. False if the span has to be read again.</summary>
    public bool Merge(MemberTable tick)
    {
        bool known = tick.Last == Last;
        if ((!known && !ContinuesWith(tick)) || !Introduce(tick))
        {
            return false;
        }
        if (known)
        {
            return true;
        }
        foreach ((int step, float share) in MakeRoom(tick.Last, tick.Step, SlideGroups))
        {
            MixGroups(tick, step, share);
        }
        TakeState(tick);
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
        };
        average.Hold(GroupSeries<Member>.Average(ticks));
        average.TakeState(newest);
        return average;
    }

    /// <summary>A tick has every process that still runs, so what is missing in it has ended.</summary>
    private void TakeState(MemberTable tick)
    {
        Total = tick.Total;
        foreach (Member member in All)
        {
            member.Live = tick.Find(member.Key)?.Live ?? false;
        }
    }
}
