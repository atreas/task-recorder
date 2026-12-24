using System.Linq;
using System.Windows;
using TaskRecorder.Model;

namespace TaskRecorder.Dialogs;

/// <summary>Shows exactly which processes would be stopped, and asks. The result is true if the user agrees.</summary>
public partial class StopDialog : Window
{
    public StopDialog(StopAnswer answer)
    {
        InitializeComponent();
        Native.UseDarkTitleBar(this);
        int count = answer.Processes.Length;
        Question.Text = count switch
        {
            0 => "Nothing here can be stopped",
            1 => "Stop this process?",
            _ => $"Stop {count} processes?",
        };
        Processes.ItemsSource = answer
            .Processes.OrderByDescending(p => p.Memory)
            .Select(p => new { Text = $"{p.Name}  ·  PID {p.Pid}, {p.Memory} MB  ·  {p.Command}", p.Command })
            .ToList();
        Kept.Text = $"{answer.Kept} left alone, because Windows, WSL, Claude or this tool needs {(answer.Kept == 1 ? "it" : "them")}.";
        Kept.Visibility = answer.Kept > 0 ? Visibility.Visible : Visibility.Collapsed;
        if (count == 0)
        {
            Warning.Visibility = StopButton.Visibility = Visibility.Collapsed;
            KeepButton.Content = "Close";
        }
    }

    private void OnStop(object sender, RoutedEventArgs e) => DialogResult = true;
}
