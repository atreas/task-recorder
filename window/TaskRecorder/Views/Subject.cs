using System;
using System.Linq;
using TaskRecorder.Model;

namespace TaskRecorder.Views;

/// <summary>
/// What the right half of the window is about: the whole PC or one side of it,
/// or a row of the list. It knows what that used at any time.
/// </summary>
public abstract class Subject(Moment moment)
{
    protected Moment Moment { get; } = moment;

    /// <summary>The side it is on, or null for the whole PC.</summary>
    public abstract string? Side { get; }

    /// <summary>The table that <see cref="Then"/> comes from.</summary>
    protected abstract UsageTable Source { get; }

    protected virtual bool IsWholePc => false;

    /// <summary>What it used at the chosen moment.</summary>
    public abstract double Then(Metric metric);

    /// <summary>Whether anything is known about it in a step of the visible time.</summary>
    public virtual bool Knows(int step) => Moment.Table.Has(step);

    /// <summary>Whether it can be known what it uses of a metric.</summary>
    public virtual bool Reveals(Metric metric) => true;

    /// <summary>What it used in a step of the visible time.</summary>
    public abstract double At(Metric metric, int step);

    /// <summary>The most it used within a step, as far as that is known.</summary>
    public virtual double Peak(Metric metric, int step) => At(metric, step);

    /// <summary>Whether it is known what it used at the chosen moment.</summary>
    public bool KnowsThen(Metric metric) => Moment.IsKnown && Reveals(metric) && Source.Measured(metric, Moment.Step);

    /// <summary>What <see cref="Then"/> is of all that the PC can do. NaN if that is not known.</summary>
    public double PercentThen(Metric metric) => Percent(Source, metric, Moment.Step, Then(metric));

    /// <summary>What <see cref="At"/> is of all that the PC can do. NaN where nothing is known.</summary>
    public double Percent(Metric metric, int step) =>
        Knows(step) && Reveals(metric) ? Percent(Moment.Table, metric, step, At(metric, step)) : double.NaN;

    private double Percent(UsageTable table, Metric metric, int step, double amount) =>
        !table.Measured(metric, step) || (metric == Metric.Disk && !table.HasBusy(step))
            ? double.NaN
            : table.Share(metric, step, amount, IsWholePc);
}

/// <summary>The whole PC, or one side of it.</summary>
/// <param name="side">One of the sides in <see cref="Group"/>, or null for both.</param>
public sealed class PcSubject(Moment moment, string? side) : Subject(moment)
{
    /// <summary>With steps this long a single second does not show in the average any more.</summary>
    private const long LongStep = 2000;

    public override string? Side { get; } = side;

    protected override UsageTable Source => Moment.Pc;

    protected override bool IsWholePc => Side == null;

    public override double Then(Metric metric) => Moment.Pc.Total(Side, metric, Moment.Step);

    public override double At(Metric metric, int step) => Moment.Table.Total(Side, metric, step);

    public override double Peak(Metric metric, int step)
    {
        double average = At(metric, step);
        bool hidesPeaks = IsWholePc && Moment.Table.Step > LongStep && metric != Metric.Memory;
        return hidesPeaks ? Math.Max(average, Moment.Table.Peak(metric, step)) : average;
    }
}

/// <summary>A row of the list, or a process that belongs to it.</summary>
public sealed class RowSubject : Subject
{
    private readonly Group? then;
    private readonly int thenStep;
    private readonly Group? past;

    public RowSubject(Moment moment, Selection choice)
        : base(moment)
    {
        Group? row = moment.Apps.Find(choice.Row);
        Group = row ?? moment.Table.Find(choice.Row);
        Process = moment.Members?.Find(choice.DetailedProcess);
        IsInside = choice.Process != null;
        IsProcess = IsInside || (choice.DetailedProcess is { } key && Group.StandsForProcesses(key));
        if (IsInside)
        {
            (then, thenStep, past) = (moment.MembersThen?.Find(choice.Process), moment.MembersStep, Process);
        }
        else
        {
            (then, thenStep, past) = (row, moment.Step, moment.Table.Find(choice.Row));
        }
    }

    /// <summary>The row, or null if it did nothing in the visible time.</summary>
    public Group? Group { get; }

    /// <summary>Whether it is about one process.</summary>
    public bool IsProcess { get; }

    /// <summary>That process, or null if it did not run in the visible time, or is not known yet.</summary>
    public Member? Process { get; }

    /// <summary>Whether the process was chosen from those of the row.</summary>
    public bool IsInside { get; }

    /// <summary>Whether there is a list of processes to choose from.</summary>
    public bool HasList => !IsProcess && Group is { HasProcesses: true };

    /// <summary>Whether there is something that can be stopped.</summary>
    public bool IsRunning => IsProcess ? Process is { Live: true } : Moment.Members?.All.Any(m => m.Live) == true;

    public override string? Side => (past ?? Group)?.Side;

    protected override UsageTable Source => Moment.Apps;

    /// <summary>What Windows says about WSL is only the sum, so rows inside it need an agent that reports.</summary>
    public override bool Knows(int step) => past != null && base.Knows(step) && (Side != Group.Wsl || Moment.Table.HasWsl(step));

    public override bool Reveals(Metric metric) => (past ?? Group)?.Reveals(metric) != false;

    public override double Then(Metric metric) => then?.At(metric, thenStep) ?? 0;

    public override double At(Metric metric, int step) => past?.At(metric, step) ?? 0;

    /// <summary>Whether it ran in a step. A process always has some memory.</summary>
    public bool Ran(int step) => Knows(step) && (!IsProcess || At(Metric.Memory, step) > 0);
}
