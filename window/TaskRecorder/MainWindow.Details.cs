using System;
using System.Collections.Generic;
using System.Collections.ObjectModel;
using System.Linq;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Media;
using TaskRecorder.Controls;
using TaskRecorder.Model;
using TaskRecorder.Theme;

namespace TaskRecorder;

public partial class MainWindow
{
    private readonly ObservableCollection<Row> processes = [];
    private readonly SteadyOrder<Member> processOrder = new();
    private readonly List<FactTable> systemFacts = [];
    private readonly FactTable usage = new(new GridLength(62), Part(1), Part(1), Part(1.9)) { Numbers = true };
    private readonly FactTable about = new(new GridLength(100), Part(1)) { Wrap = true, Margin = new Thickness(0, 6, 0, 0) };

    private readonly TextBox command = new()
    {
        IsReadOnly = true,
        TextWrapping = TextWrapping.Wrap,
        FontFamily = new FontFamily("Consolas"),
        FontSize = 12,
        BorderThickness = new Thickness(0),
        Padding = new Thickness(8, 6, 8, 6),
        Margin = new Thickness(0, 8, 0, 0),
    };

    /// <summary>What the right half is about at the chosen moment.</summary>
    /// <param name="group">The chosen row, or null if it did nothing in the visible time.</param>
    /// <param name="member">The process whose details are shown, or null.</param>
    /// <param name="then">The numbers of the chosen moment.</param>
    /// <param name="step">Where in <paramref name="then"/> that is.</param>
    private sealed class Subject(Group? group, Member? member, Group? then, int step)
    {
        public Group? Group { get; } = group;

        public Member? Member { get; } = member;

        public Group? Then { get; } = then;

        public int Step { get; } = step;
    }

    private static GridLength Part(double parts) => new(parts, GridUnitType.Star);

    private void BuildDetails()
    {
        foreach (Metric metric in Metrics.All)
        {
            var heading = new StackPanel { Orientation = Orientation.Horizontal, Margin = new Thickness(0, 0, 0, 2) };
            heading.Children.Add(
                new Border
                {
                    Width = 4,
                    Height = 14,
                    CornerRadius = new CornerRadius(2),
                    Background = Palette.Of(metric),
                    Margin = new Thickness(0, 1, 7, 0),
                }
            );
            heading.Children.Add(new TextBlock { Text = metric.Name(), FontWeight = FontWeights.SemiBold });
            var facts = new FactTable(GridLength.Auto, Part(1)) { Numbers = true, Margin = new Thickness(0, 0, 2, 0) };
            systemFacts.Add(facts);
            var quarter = new StackPanel { Margin = new Thickness(0, 0, 18, 0), ClipToBounds = true };
            quarter.Children.Add(heading);
            quarter.Children.Add(facts);
            SystemPane.Children.Add(quarter);
        }
        ProcessDetails.Children.Add(usage);
        ProcessDetails.Children.Add(about);
        ProcessDetails.Children.Add(command);

        ProcessList.ItemsSource = processes;
        ProcessList.SelectionChanged += (_, _) =>
        {
            if (!showing && ProcessList.SelectedItem is Row row)
            {
                ChooseProcess(row.Key);
            }
        };
        ProcessList.MouseRightButtonUp += (_, e) => OpenMenu(ProcessList, RowAt(e), GroupMode.Process);
        BackButton.Click += (_, _) => ChooseProcess(null);
        CopyButton.Click += (_, _) => Native.Copy(command.Text);
        FolderButton.Click += (_, _) => Native.ShowInExplorer((string)FolderButton.Tag);
        StopButton.Click += async (_, _) =>
        {
            if (process != null)
            {
                await StopAsync(process, GroupMode.Process);
            }
            else if (group != null)
            {
                await StopAsync(group, feed.Mode);
            }
        };
    }

    private void ShowDetails(Moment moment)
    {
        Subject? subject = group == null ? null : FindSubject(moment, group);
        ShowChips(moment, subject);
        cursor.Step = moment.IsNow ? null : moment.TableStep;
        cursor.InvalidateVisual();
        ThreadGrid.SetLookingBack(!moment.IsNow);

        bool list = subject is { Group.HasProcesses: true } && DetailedProcess == null;
        SetVisible(SystemPane, subject == null);
        SetVisible(ProcessesPane, list);
        SetVisible(ProcessPane, subject != null && !list);
        SetVisible(ShowAllButton, subject != null);
        SetVisible(StopButton, subject != null && IsRunning(subject));
        StopButton.Content = DetailedProcess != null ? "Stop…" : "Stop group…";
        ShowTitle(moment, subject);
        if (subject == null)
        {
            ShowSystem(moment);
        }
        else if (list)
        {
            ShowProcesses(moment);
        }
        else
        {
            ShowProcess(moment, subject);
        }
    }

    private Subject FindSubject(Moment moment, string key)
    {
        Group? now = moment.Apps.Find(key);
        Group? row = now ?? moment.Table.Find(key);
        Member? member = feed.Members?.Find(DetailedProcess);
        return process != null
            ? new Subject(row, member, moment.Members?.Find(process), moment.MembersStep)
            : new Subject(row, member, row, now != null ? moment.Step : moment.TableStep);
    }

    private bool IsRunning(Subject subject) =>
        DetailedProcess != null ? subject.Member is { Live: true } : feed.Members?.All.Any(m => m.Live) == true;

    private void ShowTitle(Moment moment, Subject? subject)
    {
        string when = moment.IsNow ? "" : " at " + moment.Stamp;
        if (subject == null)
        {
            SubjectIcon.Source = ProgramIcons.ForSide(Side);
            SubjectName.Text = SideNames[Sides.Index] + when;
            SubjectAbout.Text = "Click an app, or just type, to see only that one";
            return;
        }
        if (subject.Member is { } member)
        {
            bool part = feed.Mode != GroupMode.Process && subject.Group != null;
            SubjectIcon.Source = ProgramIcons.For(member, isProcess: true);
            SubjectName.Text = member.Name + when;
            SubjectAbout.Text =
                $"PID {member.Pid}, {(member.Live ? "running" : "ended")}{(part ? $", part of {subject.Group!.Name}" : "")}";
            return;
        }
        SubjectIcon.Source = subject.Group == null ? null : ProgramIcons.For(subject.Group, isProcess: feed.Mode == GroupMode.Process);
        SubjectName.Text = (subject.Group?.Name ?? "Nothing recorded") + when;
        SubjectAbout.Text = subject.Group == null ? "It used nothing in this time range." : subject.Group.About;
    }

    /// <summary>The numbers above the graph.</summary>
    private void ShowChips(Moment moment, Subject? subject)
    {
        bool averaged = subject != null && moment.IsNow;
        foreach (MetricChip chip in chips)
        {
            if (!moment.IsKnown)
            {
                chip.Show("–", "", averaged);
                continue;
            }
            Metric metric = chip.Metric;
            double amount = subject == null ? Total(moment.Pc, metric, moment.Step) : subject.Then?.At(metric, subject.Step) ?? 0;
            chip.Show(Format.Amount(metric, amount), PartOf(moment, metric, amount, subject), averaged);
        }
    }

    /// <summary>How much of the PC an amount is.</summary>
    private string PartOf(Moment moment, Metric metric, double amount, Subject? subject)
    {
        UsageTable table = subject == null ? moment.Pc : moment.Apps;
        if (metric == Metric.Disk && !table.HasBusy(moment.Step))
        {
            return "";
        }
        bool secret = metric == Metric.Network && amount == 0 && !moment.Table.Traced && subject?.Group is { OnWindows: true };
        string part = Format.Percent(table.Share(metric, moment.Step, amount, wholePc: subject == null && Side == null));
        return metric switch
        {
            Metric.Cpu => $"of {moment.Table.Threads} threads",
            Metric.Memory => $"{part} of {Format.Amount(metric, moment.Table.Memory)}",
            Metric.Disk => $"{part} busy",
            _ => secret ? "needs permission" : $"{part} of {Format.Amount(metric, moment.Table.NetworkFull)}",
        };
    }

    private void ShowSystem(Moment moment)
    {
        const double HeadingHeight = 26;
        const double LineHeight = 19.4;
        const int AtLeast = 3;
        int room = Math.Max(AtLeast, (int)((SystemPane.ActualHeight / SystemPane.Rows - HeadingHeight) / LineHeight));
        var highest = new Highest(moment.Table, feed.Range.Length);
        var facts = new SystemFacts(moment.Pc, moment.Step, highest, moment.IsNow ? feed.Now?.Machine : null);
        foreach (Metric metric in Metrics.All)
        {
            systemFacts[(int)metric].Show([.. facts.For(metric).Take(room)]);
        }
    }

    private void ShowProcesses(Moment moment)
    {
        const int EnoughOfCommand = 160;
        int step = moment.MembersStep;
        IReadOnlyList<Member> running =
            moment.Members == null
                ? []
                : processOrder.Arrange(
                    Highest(moment.Members.All.Where(m => m.Active(step)), step),
                    $"{sortBy}|{group}|{feed.Mode}",
                    live: moment.IsNow && feed.AverageMembers != null
                );
        string by = sortBy == Metric.Cpu ? "CPU" : sortBy.Name().ToLowerInvariant();
        ProcessesTitle.Text =
            moment.Members == null ? "Loading processes…"
            : running.Count == 0 ? "No processes at this moment"
            : $"Processes, by {by}. Click one for its details.";
        showing = true;
        Row.Fill(processes, running, (row, one) =>
        {
            var member = (Member)one;
            row.Name = member.Name + (member.Live ? "" : " (ended)");
            row.About = Format.Shorten(member.Command, EnoughOfCommand);
            row.Spoken = $"{member.Name}, PID {member.Pid}";
            row.Command = member.Command;
            row.Exe = ProcessFacts.ProgramFile(member);
            row.Icon = ProgramIcons.For(member, isProcess: true);
            row.Value = Format.Amount(sortBy, member.At(sortBy, step));
        });
        ProcessList.SelectedIndex = -1;
        showing = false;
    }

    private void ShowProcess(Moment moment, Subject subject)
    {
        Member? member = subject.Member;
        double swapped = subject.Then?.At(Metric.Swap, subject.Step) ?? 0;
        usage.Show(ProcessFacts.Usage(moment, (subject.Then, subject.Step), History(), new Highest(moment.Table, feed.Range.Length)));
        RunningProcess? running = moment.IsNow && feed.Now?.Process is { } process && process.Key == member?.Key ? process : null;
        about.Show(member != null ? ProcessFacts.About(member, swapped, running) : ProcessFacts.About(subject.Group, swapped));

        string line = member?.Command ?? "";
        if (command.Text != line)
        {
            command.Text = line; // only then, or the user could not select a part of it
        }
        string? file = member == null ? null : ProcessFacts.ProgramFile(member);
        FolderButton.Tag = file;
        SetVisible(command, line.Length > 0);
        SetVisible(CopyButton, line.Length > 0);
        SetVisible(FolderButton, file != null);
        SetVisible(BackButton, this.process != null);
        SetVisible(ProcessBar, member != null);
    }
}
