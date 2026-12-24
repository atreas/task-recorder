using System;
using System.Linq;
using System.Threading.Tasks;
using System.Windows;
using TaskRecorder.Connection;
using TaskRecorder.Model;
using TaskRecorder.Views;

namespace TaskRecorder.Dialogs;

/// <summary>
/// Shows exactly which processes would be stopped, and stops those if the user
/// agrees. It stays open if that did not work for all of them.
/// </summary>
public partial class StopDialog : Window
{
    private readonly IRecorder recorder;
    private readonly string key;
    private readonly GroupMode mode;
    private StopItem[] agreed = [];

    /// <param name="recorder">Does it.</param>
    /// <param name="key">What to stop.</param>
    /// <param name="mode">What kind of row that is.</param>
    public StopDialog(IRecorder recorder, string key, GroupMode mode)
    {
        (this.recorder, this.key, this.mode) = (recorder, key, mode);
        InitializeComponent();
        Native.UseDarkTitleBar(this);
        Question.Text = "Checking what belongs to it…";
        Loaded += async (_, _) => await TryAsync(AskAsync);
        StopButton.Click += async (_, _) => await TryAsync(StopAsync);
    }

    private async Task TryAsync(Func<Task> action)
    {
        StopButton.IsEnabled = false;
        try
        {
            await action();
        }
        catch (RecorderException e)
        {
            Say("That did not work", e.Message);
            End();
        }
        StopButton.IsEnabled = true;
    }

    /// <summary>Finds out what would be stopped.</summary>
    private async Task AskAsync()
    {
        StopAnswer answer = await recorder.StopAsync(new StopRequest { Group = key, Mode = mode.Name() });
        agreed = [.. answer.Processes.OrderByDescending(p => p.Memory)];
        Processes.ItemsSource = agreed;
        Kept.SetVisible(answer.Kept > 0);
        Kept.Text = $"{answer.Kept} left alone, because Windows, WSL, Claude or this tool needs {(answer.Kept == 1 ? "it" : "them")}.";
        if (agreed.Length == 0)
        {
            Say("Nothing here can be stopped", "");
            return;
        }
        Say(agreed.Length == 1 ? "Stop this process?" : $"Stop {agreed.Length} processes?", "Unsaved work in them is lost.");
        CloseButton.Content = "Keep running";
        StopButton.SetVisible(true);
    }

    private async Task StopAsync()
    {
        var order = new StopRequest
        {
            Group = key,
            Mode = mode.Name(),
            Really = true,
            Agreed = [.. agreed.Select(p => p.Key)],
        };
        StopAnswer answer = await recorder.StopAsync(order);
        StopItem[] others = [.. agreed.Where(p => answer.Processes.All(stopped => stopped.Key != p.Key))];
        if (others.Length == 0)
        {
            Close();
            return;
        }
        Processes.ItemsSource = others;
        Kept.SetVisible(false);
        Say(
            answer.Processes.Length == 0 ? "Nothing was stopped" : $"{answer.Processes.Length} of {agreed.Length} stopped",
            "These had ended already, or Windows did not allow it:"
        );
        End();
    }

    private void Say(string heading, string explanation)
    {
        Explanation.Text = explanation;
        Explanation.SetVisible(explanation.Length > 0);
        Question.Announce(heading);
    }

    private void End()
    {
        StopButton.SetVisible(false);
        CloseButton.Content = "Close";
    }
}
