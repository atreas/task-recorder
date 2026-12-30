using System;
using System.Collections.Generic;
using System.Linq;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Controls;
using TaskRecorder.Connection;
using TaskRecorder.Controls;
using TaskRecorder.Dialogs;
using TaskRecorder.Model;
using TaskRecorder.Theme;
using TaskRecorder.Views;
using Xunit;

namespace TaskRecorder.Tests;

[Collection(UiTests.Name)]
public sealed class DialogTests : IDisposable
{
    private static readonly StopItem Small = new()
    {
        Key = "small",
        Name = "Small",
        Memory = 10,
    };
    private static readonly StopItem Big = new()
    {
        Key = "big",
        Name = "Big",
        Memory = 900,
    };

    private readonly FakeRecorder recorder = new();
    private readonly TemporaryFolder folder = new();
    private readonly Look look;
    private readonly Ui ui;
    private Appearance? shown; // in the window behind
    private bool closed;

    public DialogTests(Ui ui) => (this.ui, look) = (ui, Look.Load(folder.Path));

    public void Dispose() => folder.Dispose();

    // ---- stopping something

    [Fact]
    public Task Exactly_what_was_shown_is_stopped()
    {
        var requests = new List<StopRequest>();
        recorder.Stop = request =>
        {
            requests.Add(request);
            return new StopAnswer { Processes = [Small, Big] };
        };
        return WithDialogAsync(
            () => new StopDialog(recorder, Tables.Anna, GroupMode.Owner),
            async dialog =>
            {
                await ui.WaitForAsync("the question", () => dialog.StopButton.IsVisible);
                Assert.Equal("Stop 2 processes?", dialog.Question.Text);
                Assert.Equal([Big, Small], dialog.Processes.Items.Cast<StopItem>());
                Assert.Equal((Tables.Anna, "owner", false), (requests.Single().Group, requests.Single().Mode, requests.Single().Really));

                await Ui.PressAsync(dialog.StopButton);

                Assert.True(closed);
                Assert.True(requests.Last().Really);
                Assert.Equal(["big", "small"], requests.Last().Agreed);
            }
        );
    }

    [Fact]
    public Task What_could_not_be_stopped_is_listed()
    {
        recorder.Stop = request => new StopAnswer { Processes = request.Really ? [Small] : [Small, Big] };
        return WithDialogAsync(
            () => new StopDialog(recorder, Tables.Anna, GroupMode.Owner),
            async dialog =>
            {
                await ui.WaitForAsync("the question", () => dialog.StopButton.IsVisible);
                await Ui.PressAsync(dialog.StopButton);

                Assert.False(closed);
                Assert.Equal("1 of 2 stopped", dialog.Question.Text);
                Assert.Equal([Big], dialog.Processes.Items.Cast<StopItem>());
                Assert.False(dialog.StopButton.IsVisible);
            }
        );
    }

    [Fact]
    public Task What_others_need_is_left_alone()
    {
        recorder.Stop = _ => new StopAnswer { Kept = 3 };
        return WithDialogAsync(
            () => new StopDialog(recorder, Tables.Anna, GroupMode.Owner),
            async dialog =>
            {
                await ui.WaitForAsync("the answer", () => dialog.Kept.IsVisible);

                Assert.Equal("Nothing here can be stopped", dialog.Question.Text);
                Assert.StartsWith("3 left alone, because ", dialog.Kept.Text, StringComparison.Ordinal);
                Assert.False(dialog.StopButton.IsVisible);
            }
        );
    }

    // ---- the settings

    [Fact]
    public Task Only_what_was_changed_is_saved() =>
        WithDialogAsync(
            () => new SettingsDialog(recorder.Status, recorder, look, () => shown = look.Appearance),
            async dialog =>
            {
                dialog.Autostart.IsChecked = true;
                await Ui.PressAsync(dialog.SaveButton);

                Assert.True(closed);
                Assert.Equal((null, true), (recorder.Changes.Single().Settings, recorder.Changes.Single().Autostart));
            }
        );

    [Fact]
    public Task Updates_can_be_turned_off()
    {
        (recorder.Status.Updates, recorder.Status.Version) = (true, "1.2.3");
        return WithDialogAsync(
            () => new SettingsDialog(recorder.Status, recorder, look, () => shown = look.Appearance),
            async dialog =>
            {
                Assert.True(dialog.Updates.IsVisible);
                Assert.Equal("Version 1.2.3", dialog.Version.Text);
                dialog.Updates.IsChecked = false;
                await Ui.PressAsync(dialog.SaveButton);

                Assert.Equal((null, false), (recorder.Changes.Single().Autostart, recorder.Changes.Single().Updates));
            }
        );
    }

    [Fact]
    public Task A_copy_that_was_not_installed_has_no_choice_about_updates() =>
        WithDialogAsync(
            () => new SettingsDialog(recorder.Status, recorder, look, () => shown = look.Appearance),
            async dialog =>
            {
                Assert.False(dialog.Updates.IsVisible);
                await Ui.PressAsync(dialog.SaveButton);

                Assert.Empty(recorder.Changes);
            }
        );

    [Fact]
    public Task Without_changes_there_is_nothing_to_save()
    {
        recorder.Status.Settings.WarnFreeGB = 1 / 3.0; // is shown as 0.333
        return WithDialogAsync(
            () => new SettingsDialog(recorder.Status, recorder, look, () => shown = look.Appearance),
            async dialog =>
            {
                Assert.Equal("0.333", dialog.WarnFreeGB.Text);
                await Ui.PressAsync(dialog.SaveButton);

                Assert.True(closed);
                Assert.Empty(recorder.Changes);
            }
        );
    }

    [Fact]
    public Task A_number_that_is_not_clear_is_not_saved() =>
        WithDialogAsync(
            () => new SettingsDialog(recorder.Status, recorder, look, () => shown = look.Appearance),
            async dialog =>
            {
                dialog.NetworkMbps.Text = "1,000";
                await Ui.PressAsync(dialog.SaveButton);

                Assert.False(closed);
                Assert.Empty(recorder.Changes);
                Assert.Equal("“1,000” is not a clear number. Write it like 2.5 or 1000.", dialog.Problem.Text);

                dialog.NetworkMbps.Text = "1000";
                await Ui.PressAsync(dialog.SaveButton);

                Assert.True(closed);
                Assert.Equal(1000, recorder.Changes.Single().Settings!.NetworkMbps);
            }
        );

    [Fact]
    public Task The_dialog_stays_open_if_the_recorder_refuses()
    {
        recorder.Refusal = "Not today.";
        return WithDialogAsync(
            () => new SettingsDialog(recorder.Status, recorder, look, () => shown = look.Appearance),
            async dialog =>
            {
                dialog.Guard.IsChecked = true;
                await Ui.PressAsync(dialog.SaveButton);

                Assert.False(closed);
                Assert.Equal("Not today.", dialog.Problem.Text);
                Assert.True(dialog.SaveButton.IsEnabled);
            }
        );
    }

    [Fact]
    public Task The_appearance_changes_at_once_and_goes_back_on_cancel() =>
        WithDialogAsync(
            () => new SettingsDialog(recorder.Status, recorder, look, () => shown = look.Appearance),
            async dialog =>
            {
                await Ui.PressAsync((RadioButton)dialog.LineStyles.Children[(int)LineStyle.Steps]);
                await Ui.PressAsync((RadioButton)dialog.LineWidths.Children[0]);
                await Ui.PressAsync(dialog.LargerButton);
                dialog.Filled.IsChecked = true;

                var chosen = new Appearance
                {
                    Scale = 1.1,
                    LineWidth = 1,
                    Style = LineStyle.Steps,
                    Filled = true,
                };
                Assert.Equal(chosen, shown);
                Assert.Equal("110%", dialog.ScaleText.Text);

                dialog.Close();
                Assert.Equal(new Appearance(), shown);
            }
        );

    [Fact]
    public Task The_appearance_is_saved_without_asking_the_recorder() =>
        WithDialogAsync(
            () => new SettingsDialog(recorder.Status, recorder, look, () => shown = look.Appearance),
            async dialog =>
            {
                await Ui.PressAsync((RadioButton)dialog.LineStyles.Children[(int)LineStyle.Straight]);
                await Ui.PressAsync(dialog.SaveButton);

                Assert.True(closed);
                Assert.Empty(recorder.Changes);
                Assert.Equal(LineStyle.Straight, shown!.Style);
                Assert.Equal(shown, Look.Load(folder.Path).Appearance);
            }
        );

    [Fact]
    public Task It_can_look_for_a_new_version_and_install_it()
    {
        (recorder.Status.Updates, recorder.Status.Version) = (false, "1.2.3");
        return WithDialogAsync(
            () => new SettingsDialog(recorder.Status, recorder, look, () => shown = look.Appearance),
            async dialog =>
            {
                await Ui.PressAsync(dialog.UpdateButton);
                Assert.Equal("Version 1.2.3 is the latest.", dialog.Version.Text);

                recorder.Newer = "1.3.0";
                await Ui.PressAsync(dialog.UpdateButton);
                Assert.Equal(("Version 1.3.0 is available.", "Update now"), (dialog.Version.Text, dialog.UpdateButton.Content));
                Assert.DoesNotContain("update", recorder.Asked);

                await Ui.PressAsync(dialog.UpdateButton);
                Assert.Contains("update", recorder.Asked);
            }
        );
    }

    // ---- the threads that a process may use

    [Fact]
    public Task Only_the_chosen_threads_are_allowed()
    {
        var requests = new List<TuneRequest>();
        recorder.Tune = request =>
        {
            requests.Add(request);
            return new TuneAnswer
            {
                Count = 2,
                Every = 0b0011,
                Any = 0b0111,
                Total = 4,
            };
        };
        return WithDialogAsync(
            () => new AffinityDialog(new Target(recorder, new Window(), Tables.Anna, GroupMode.Owner)),
            async dialog =>
            {
                await ui.WaitForAsync("the threads", () => dialog.SetButton.IsVisible);
                CheckBox[] boxes = [.. dialog.Threads.Children.Cast<CheckBox>()];
                Assert.Equal([true, true, true, false], boxes.Select(b => b.IsChecked == true));
                Assert.Contains("Now they differ", dialog.Explanation.Text, StringComparison.Ordinal);

                await Ui.PressAsync(dialog.NoneButton);
                Assert.False(dialog.SetButton.IsEnabled); // it needs at least one
                boxes[3].IsChecked = true;
                await Ui.PressAsync(dialog.SetButton);

                Assert.True(closed);
                Assert.Equal((Tables.Anna, "owner", 0b1000ul), (requests.Last().Group, requests.Last().Mode, requests.Last().Threads));
            }
        );
    }

    [Fact]
    public Task Magnified_dialogs_still_fit_on_the_screen()
    {
        recorder.Tune = _ => new TuneAnswer
        {
            Count = 1,
            Every = ulong.MaxValue,
            Any = ulong.MaxValue,
            Total = 64,
        };
        return WithDialogAsync(
            () => new AffinityDialog(new Target(recorder, new Window(), Tables.Anna, GroupMode.Owner)),
            async dialog =>
            {
                Magnifier.Apply(2);
                dialog.MaxHeight = 500; // as on a small screen
                await ui.WaitForAsync("the threads", () => dialog.SetButton.IsVisible);
                dialog.UpdateLayout();

                Assert.True(dialog.ActualHeight <= 500);
                var content = (FrameworkElement)dialog.Content;
                double bottom = dialog.SetButton.TranslatePoint(new Point(0, dialog.SetButton.ActualHeight), content).Y;
                Assert.True(bottom <= content.ActualHeight, $"{bottom} of {content.ActualHeight}");
                Assert.True(dialog.Choice.ScrollableHeight > 0);
            }
        );
    }

    [Fact]
    public Task Threads_of_what_others_need_cannot_be_chosen()
    {
        recorder.Tune = _ => new TuneAnswer { Kept = 1 };
        return WithDialogAsync(
            () => new AffinityDialog(new Target(recorder, new Window(), Tables.Anna, GroupMode.Owner)),
            async dialog =>
            {
                await ui.WaitForAsync("the answer", () => dialog.Question.Text == "This cannot be changed");
                Assert.False(dialog.SetButton.IsVisible);
                Assert.Equal("Windows, WSL or this tool needs it, so it is left alone.", dialog.Explanation.Text);
            }
        );
    }

    [Theory]
    [InlineData(2, 0, null)]
    [InlineData(0, 0, "It does not run any more.")]
    [InlineData(0, 1, "That was not allowed for this process.")]
    [InlineData(2, 1, "That was not allowed for 1 of 3 processes.")]
    public void What_was_refused_is_said(int count, int refused, string? problem)
    {
        string? said = Target.Problem(new TuneAnswer { Count = count, Refused = refused });

        Assert.Equal(problem == null, said == null);
        Assert.StartsWith(problem ?? "", said ?? "", StringComparison.Ordinal);
    }

    [Theory]
    [InlineData("1000", 1000.0)]
    [InlineData(" 2.5 ", 2.5)]
    [InlineData("2,5", 2.5)]
    [InlineData("0.125", .125)]
    [InlineData("1,000", null)] // a thousand, or one
    [InlineData("1.000.000", null)]
    [InlineData("0", null)]
    [InlineData("-1", null)]
    [InlineData("1e3", null)]
    [InlineData("many", null)]
    [InlineData("", null)]
    public void Numbers_can_have_a_point_or_a_comma(string text, double? number) => Assert.Equal(number, SettingsDialog.Number(text));

    // ---- the events

    [Fact]
    public Task The_newest_event_comes_first() =>
        WithDialogAsync(
            () => new IncidentsDialog([new Incident { Start = 1, Text = "Old" }, new Incident { Start = 2, Text = "New" }]),
            async dialog =>
            {
                IncidentButton[] buttons = [.. dialog.List.Children.Cast<IncidentButton>()];
                Assert.Equal(["New", "Old"], buttons.Select(b => b.Incident.Text));

                await Ui.PressAsync(buttons[1]);

                Assert.True(closed);
                Assert.Equal("Old", dialog.Chosen?.Text);
            }
        );

    private Task WithDialogAsync<T>(Func<T> open, Func<T, Task> test)
        where T : Window =>
        ui.RunAsync(async () =>
        {
            T dialog = open();
            dialog.Closed += (_, _) => closed = true;
            Ui.ShowOutOfSight(dialog);
            try
            {
                await test(dialog);
            }
            finally
            {
                dialog.Close();
            }
        });
}
