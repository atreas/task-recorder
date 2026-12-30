using System.Collections.Generic;
using System.Linq;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Controls;
using TaskRecorder.Connection;
using TaskRecorder.Model;
using TaskRecorder.Views;

namespace TaskRecorder.Dialogs;

/// <summary>Chooses the threads of the processor that some processes may run on.</summary>
public partial class AffinityDialog : Window
{
    private readonly Target target;

    public AffinityDialog(Target target)
    {
        this.target = target;
        InitializeComponent();
        Native.UseDarkTitleBar(this);
        Question.Text = "Checking how it is now…";
        Loaded += async (_, _) => await AskAsync();
        AllButton.Click += (_, _) => Check(true);
        NoneButton.Click += (_, _) => Check(false);
        SetButton.Click += async (_, _) => await SetAsync();
    }

    private IEnumerable<CheckBox> Boxes => Threads.Children.Cast<CheckBox>();

    private ulong Chosen => Boxes.Select((box, i) => box.IsChecked == true ? 1ul << i : 0).Aggregate(0ul, (all, bit) => all | bit);

    private async Task AskAsync()
    {
        TuneAnswer now;
        try
        {
            now = await target.GetTuningAsync();
        }
        catch (RecorderException e)
        {
            Say("That did not work", e.Message);
            return;
        }
        if (now.Count == 0)
        {
            Say("This cannot be changed", Target.Problem(now) ?? "");
            return;
        }
        if (now.Total == 0)
        {
            Say("This cannot be changed", "It only works on processors with up to 64 threads.");
            return;
        }
        string who = now.Count == 1 ? "this process" : $"these {now.Count} processes";
        string differ = now.Every == now.Any ? "" : " Now they differ: a mark means that at least one of them may use it.";
        Say($"Which threads of the processor may {who} use?", $"It lasts until {(now.Count == 1 ? "it ends" : "they end")}.{differ}");
        for (int i = 0; i < now.Total; i++)
        {
            var box = new CheckBox
            {
                Content = $"{i}",
                IsChecked = (now.Any >> i & 1) == 1,
                Margin = new Thickness(0, 4, 0, 4),
            };
            box.Checked += (_, _) => AllowSetting();
            box.Unchecked += (_, _) => AllowSetting();
            Threads.Children.Add(box);
        }
        AllowSetting();
        Choice.SetVisible(true);
        SetButton.SetVisible(true);
        CloseButton.Content = "Cancel";
    }

    private void Check(bool on)
    {
        foreach (CheckBox box in Boxes)
        {
            box.IsChecked = on;
        }
    }

    /// <summary>A process needs at least one thread.</summary>
    private void AllowSetting() => SetButton.IsEnabled = Chosen != 0;

    private async Task SetAsync()
    {
        SetButton.IsEnabled = false;
        string? problem;
        try
        {
            problem = Target.Problem(await target.SetThreadsAsync(Chosen));
        }
        catch (RecorderException e)
        {
            problem = e.Message;
        }
        if (problem == null)
        {
            Close();
            return;
        }
        Problem.SetVisible(true);
        Problem.Announce(problem);
        AllowSetting();
    }

    private void Say(string heading, string explanation)
    {
        Explanation.Text = explanation;
        Question.Announce(heading);
    }
}
