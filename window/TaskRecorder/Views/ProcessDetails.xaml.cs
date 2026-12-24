using System;
using System.Windows;
using System.Windows.Controls;
using TaskRecorder.Controls;

namespace TaskRecorder.Views;

/// <summary>Everything about one process, or about a row that does not stand for processes.</summary>
public partial class ProcessDetails : UserControl
{
    private readonly FactTable usage = new(new GridLength(62), Part(1), Part(1), Part(1.9)) { Numbers = true };
    private readonly FactTable about = new(new GridLength(100), Part(1)) { Wrap = true, Margin = new Thickness(0, 6, 0, 0) };
    private string? shown;
    private string? file;

    public ProcessDetails()
    {
        InitializeComponent();
        Facts.Children.Insert(0, usage);
        Facts.Children.Insert(1, about);
        BackButton.Click += (_, _) => BackClicked?.Invoke(this, EventArgs.Empty);
        CopyButton.Click += (_, _) => Native.Copy(CommandBox.Text);
        FolderButton.Click += (_, _) => Native.ShowInExplorer(file!);
        // Whoever opens a process with a double click should not press a button with the second one.
        Bar.PreviewMouseLeftButtonDown += (_, e) => e.Handled = e.ClickCount > 1;
    }

    public event EventHandler? BackClicked;

    public void Show(Scene scene, RowSubject row)
    {
        usage.Show(ProcessFacts.Usage(scene.Moment, row));
        about.Show(ProcessFacts.About(scene, row));
        string command = row.Process?.Command ?? "";
        if (CommandBox.Text != command)
        {
            CommandBox.Text = command; // only then, or nobody could select a part of it
        }
        file = row.Process?.WindowsFile;
        CommandBox.SetVisible(command.Length > 0);
        CopyButton.SetVisible(command.Length > 0);
        FolderButton.SetVisible(file != null);
        BackButton.SetVisible(row.IsInside);
        Bar.SetVisible(row.IsProcess);

        string? key = scene.Choice.DetailedProcess ?? scene.Choice.Row;
        if (key != shown)
        {
            shown = key;
            Scroller.ScrollToTop();
        }
    }

    private static GridLength Part(double parts) => new(parts, GridUnitType.Star);
}
