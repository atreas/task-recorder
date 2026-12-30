using System;
using System.Linq;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Controls.Primitives;
using System.Windows.Input;
using TaskRecorder.Controls;
using Xunit;

namespace TaskRecorder.Tests;

[Collection(UiTests.Name)]
public sealed class SplitPanelTests(Ui ui)
{
    private const double Room = 1000; // for two parts that need 400 and 300

    [Theory]
    [InlineData(500, 500)]
    [InlineData(250, 400)] // a little too small
    [InlineData(750, 700)]
    [InlineData(190, 0)] // much too small
    [InlineData(860, Room)]
    public void A_part_that_gets_too_small_disappears(double wanted, double first) =>
        Assert.Equal(first, SplitPanel.Settle(wanted, Room, 400, 300));

    [Theory]
    [InlineData(700, 400)]
    [InlineData(350, 200)]
    [InlineData(0, 0)]
    public void Without_enough_room_both_parts_get_less(double room, double first) =>
        Assert.Equal(first, SplitPanel.Fit(500, room, 400, 300));

    [Fact]
    public Task The_bar_hides_a_part_and_brings_it_back() =>
        WithPanelAsync(
            (panel, first, second) =>
            {
                Assert.Equal((500, 500), (first.ActualWidth, second.ActualWidth));

                Drag(panel, -50);
                Assert.Equal((450, 550), (first.ActualWidth, second.ActualWidth));

                Drag(panel, -300);
                Assert.False(first.IsVisible);
                Assert.Equal((0, Room), (panel.Share, second.ActualWidth));

                Drag(panel, 250);
                Assert.True(first.IsVisible);
                Assert.Equal(400, first.ActualWidth);

                Drag(panel, 500);
                Assert.False(second.IsVisible);
                Drag(panel, 0); // a click
                Assert.Equal(500, second.ActualWidth);
            }
        );

    [Fact]
    public Task The_arrow_keys_move_the_bar_too() =>
        WithPanelAsync(
            (panel, first, _) =>
            {
                Ui.Press(Key.Left, Bar(panel));
                panel.UpdateLayout();
                Assert.Equal(480, first.ActualWidth);

                for (int i = 0; i < 5; i++) // four steps to its smallest size, and one more
                {
                    Ui.Press(Key.Left, Bar(panel));
                }
                Assert.Equal(0, panel.Share);

                Ui.Press(Key.Right, Bar(panel));
                panel.UpdateLayout();
                Assert.Equal(400, first.ActualWidth);
            }
        );

    [Fact]
    public Task One_part_can_have_everything_for_a_while() =>
        WithPanelAsync(
            (panel, first, second) =>
            {
                panel.Only = second;
                panel.UpdateLayout();
                Assert.False(first.IsVisible || Bar(panel).IsVisible);
                Assert.Equal(panel.ActualWidth, second.ActualWidth);

                panel.Only = null;
                panel.UpdateLayout();
                Assert.Equal(500, first.ActualWidth);
            }
        );

    private static Thumb Bar(SplitPanel panel) => panel.Children.OfType<Thumb>().Single();

    private static void Drag(SplitPanel panel, double by)
    {
        Thumb bar = Bar(panel);
        bar.RaiseEvent(new DragStartedEventArgs(0, 0));
        if (by != 0)
        {
            bar.RaiseEvent(new DragDeltaEventArgs(by, 0));
        }
        bar.RaiseEvent(new DragCompletedEventArgs(by, 0, canceled: false));
        panel.UpdateLayout();
    }

    private Task WithPanelAsync(Action<SplitPanel, Border, Border> test) =>
        ui.RunAsync(() =>
        {
            const double Bar = 10;
            (Border first, Border second) = (new Border(), new Border());
            var panel = new SplitPanel
            {
                LeastFirst = 400,
                LeastSecond = 300,
                Width = Room + Bar,
            };
            panel.Children.Add(first);
            panel.Children.Add(second);
            panel.Share = panel.UsualShare;
            var window = new Window { Content = panel, Width = 1200 };
            Ui.ShowOutOfSight(window);
            try
            {
                test(panel, first, second);
            }
            finally
            {
                window.Close();
            }
            return Task.CompletedTask;
        });
}
