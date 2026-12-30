using System;
using System.Windows.Controls;
using System.Windows.Media;
using TaskRecorder.Model;
using TaskRecorder.Theme;

namespace TaskRecorder.Views;

/// <summary>Says what the right half is about, and stops it.</summary>
public partial class SubjectHeader : UserControl
{
    public SubjectHeader()
    {
        InitializeComponent();
        StopButton.Click += (_, _) => StopClicked?.Invoke(this, EventArgs.Empty);
        ShowAllButton.Click += (_, _) => ShowAllClicked?.Invoke(this, EventArgs.Empty);
    }

    public event EventHandler? StopClicked;

    public event EventHandler? ShowAllClicked;

    public void Show(Scene scene)
    {
        RowSubject? row = scene.Row;
        (ImageSource? icon, string name, string about) = row != null ? Describe(row, scene.Moment) : Describe(scene.Choice.Side);
        IconImage.Source = icon;
        NameText.Text = name + (scene.Moment.IsNow ? "" : " at " + scene.Moment.Stamp);
        AboutText.Text = about;
        ShowAllButton.SetVisible(row != null);
        StopButton.SetVisible(row is { IsRunning: true });
        StopButton.Content = row is { IsProcess: true } ? "Stop…" : "Stop group…";
    }

    private static (ImageSource? Icon, string Name, string About) Describe(string? side) =>
        (ProgramIcons.ForSide(side), Sides.Name(side), "Click an app to see only that one. Drag on the graph to look back.");

    private static (ImageSource? Icon, string Name, string About) Describe(RowSubject row, Moment moment)
    {
        if (row.Process is { } process)
        {
            string state = process.Live ? "running" : "ended";
            string whole = row.IsInside && row.Group != null ? $", part of {row.Group.Name}" : "";
            return (ProgramIcons.For(process, isProcess: true), process.Name ?? "", $"PID {process.Pid}, {state}{whole}");
        }
        if (row.Group is not { } group)
        {
            return (null, "Nothing recorded", "It used nothing in this time range.");
        }
        bool unknown = row.IsInside && moment.Members != null;
        string about = unknown ? "Nothing was recorded about that process in this time range." : group.About ?? "";
        return (ProgramIcons.For(group, isProcess: moment.Table.Mode == GroupMode.Process), group.Name ?? "", about);
    }
}
