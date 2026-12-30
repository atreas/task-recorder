using System;
using System.Collections.Generic;
using System.Linq;
using System.Windows.Controls;
using System.Windows.Input;
using TaskRecorder.Controls;
using TaskRecorder.Model;
using TaskRecorder.Theme;

namespace TaskRecorder.Views;

/// <summary>
/// The processes of the chosen app. The arrow keys only go up and down in it; a
/// click or Enter opens a process.
/// </summary>
public partial class MemberList : UserControl
{
    private readonly RowList rows;
    private readonly SteadyOrder<Member> order = new();
    private string? marked; // rows can change places between pressing a button and letting it go

    public MemberList()
    {
        InitializeComponent();
        rows = new RowList(List);
        rows.Selected += (_, row) => marked = row.Key;
        RowMenu.AddTo(List, key => TargetOf?.Invoke(key));
        List.PreviewMouseLeftButtonUp += (_, e) =>
        {
            if (e.OriginalSource.FindRow() != null)
            {
                Open();
            }
        };
        List.PreviewKeyDown += (_, e) =>
        {
            if (e.Key == Key.Enter)
            {
                Open();
                e.Handled = true;
            }
        };
    }

    /// <summary>The user wants to see the details of the process with this key.</summary>
    public event EventHandler<string>? Opened;

    /// <summary>Returns the process with a key, for its menu.</summary>
    public Func<string, Target>? TargetOf { get; set; }

    public void Show(Scene scene)
    {
        const int EnoughOfCommand = 160;
        Moment moment = scene.Moment;
        Metric metric = scene.Choice.SortBy;
        Member[] running =
        [
            .. (moment.MembersThen?.All ?? []).Where(m => m.Active(moment.MembersStep)).HighestFirst(metric, moment.MembersStep),
        ];
        Title.Text = Describe(moment, running.Length, metric);
        bool averaged = moment.MembersThen != moment.Members;
        IReadOnlyList<Member> arranged = order.Arrange(
            running,
            about: (metric, scene.Choice.Row, moment.Table.Mode, averaged),
            live: averaged
        );
        rows.Fill(arranged, marked, (row, member) =>
        {
            row.Id = $"PID {member.Pid}";
            row.Name = member.Name + (member.Live ? "" : " (ended)");
            row.About = Format.Shorten(member.Command, EnoughOfCommand);
            row.Command = member.Command;
            row.WindowsFile = member.WindowsFile;
            row.Icon = ProgramIcons.For(member, isProcess: true);
            row.Value = Format.Amount(metric, member.At(metric, moment.MembersStep));
        });
    }

    private static string Describe(Moment moment, int rows, Metric metric)
    {
        if (moment.MembersThen is not { } members)
        {
            return "Loading processes…";
        }
        if (rows == 0)
        {
            return "No processes at this moment";
        }
        string by = metric is Metric.Cpu or Metric.Gpu ? metric.Name() : metric.Name().ToLowerInvariant();
        string shown =
            moment.IsNow && members.Total > rows ? $"{rows} of {Format.Count(members.Total)} processes"
            : members.Total > members.All.Count ? "The largest processes" // of an app with many
            : "Processes";
        return $"{shown}, by {by}. Click one for its details.";
    }

    private void Open()
    {
        if (rows.Find(marked) >= 0)
        {
            Opened?.Invoke(this, marked!);
        }
    }
}
