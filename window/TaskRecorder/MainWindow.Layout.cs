using System;
using System.ComponentModel;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Input;
using System.Windows.Media;
using TaskRecorder.Theme;
using TaskRecorder.Views;

namespace TaskRecorder;

/// <summary>How large the window and its parts are, and the small window that only has the graph.</summary>
public partial class MainWindow
{
    private const double Notch = 120; // of the mouse wheel

    private static readonly Size Usual = new(1400, 940);
    private static readonly Size Least = new(960, 680);
    private static readonly Size UsualCompact = new(640, 330);
    private static readonly Size LeastCompact = new(340, 200);

    private Rect? wholePlace; // where the whole window was before it became small
    private double wheel; // what was turned since the last step
    private string? title; // without what is shown

    private void PrepareLayout()
    {
        Magnifier.Apply(look.Appearance.Scale);
        ListSplit.Share = look.ListShare ?? ListSplit.UsualShare;
        GraphSplit.Share = look.GraphShare ?? GraphSplit.UsualShare;
        ListSplit.Changed += (_, _) => KeepShares();
        GraphSplit.Changed += (_, _) => KeepShares();
        CompactButton.Click += (_, _) => SwitchCompact();
        FullButton.Click += (_, _) => SwitchCompact();
        SubjectCard.ContextMenu = CompactMenu();
        PreviewMouseWheel += OnWheel;
        MouseEnter += (_, _) => FadeFullButton();
        MouseLeave += (_, _) => FadeFullButton();
        FullButton.IsKeyboardFocusedChanged += (_, _) => FadeFullButton();
        ShowParts();
        Place();
    }

    protected override void OnClosing(CancelEventArgs e)
    {
        base.OnClosing(e);
        feed.Pause();
        KeepPlace();
        look.Save();
    }

    // ---- the parts

    private void KeepShares()
    {
        // At the usual size it stays that, even if a later version has another one.
        look.ListShare = ListSplit.Share == ListSplit.UsualShare ? null : ListSplit.Share;
        look.GraphShare = GraphSplit.Share == GraphSplit.UsualShare ? null : GraphSplit.Share;
        look.Save();
        Update();
    }

    private void BringListBack()
    {
        if (!ListSplit.Shows(ListCard))
        {
            ListSplit.Share = ListSplit.UsualShare;
            KeepShares();
            UpdateLayout(); // so that the filter can have the focus
        }
    }

    /// <summary>Shows what belongs to the whole window, or to the small one.</summary>
    private void ShowParts()
    {
        bool compact = look.Compact;
        foreach (UIElement part in new UIElement[] { Toolbar, Incidents, Header, Footer })
        {
            part.SetVisible(!compact);
        }
        ListSplit.Only = compact ? SubjectCard : null;
        GraphSplit.Only = compact ? Graph : null;
        Page.Margin = compact ? new Thickness(0) : new Thickness(16, 12, 16, 8);
        ListSplit.Margin = new Thickness(0, compact ? 0 : 6, 0, 0);
        SubjectCard.Padding = compact ? new Thickness(8) : new Thickness(14, 10, 14, 10);
        SubjectCard.CornerRadius = new CornerRadius(compact ? 0 : 7);
        ContextMenuService.SetIsEnabled(SubjectCard, compact);
        MomentBar.Compact = compact;
        // There it lies on the graph, or that would move away from under the pointer.
        Grid.SetRow(MomentBar, compact ? 3 : 2);
        MomentBar.Margin = compact ? new Thickness(42, 12, 0, 0) : new Thickness(0, 8, 0, 0);
        MomentBar.HorizontalAlignment = compact ? HorizontalAlignment.Left : HorizontalAlignment.Stretch;
        MomentBar.VerticalAlignment = compact ? VerticalAlignment.Top : VerticalAlignment.Stretch;
        FullButton.SetVisible(compact);
        FadeFullButton();
        Topmost = compact && look.OnTop;
    }

    /// <summary>The way out of the small window only shows up when somebody might look for it.</summary>
    private void FadeFullButton() => FullButton.Opacity = IsMouseOver || FullButton.IsKeyboardFocused ? 1 : 0;

    // ---- the small window

    private bool SwitchCompact()
    {
        KeepPlace();
        if (!look.Compact)
        {
            wholePlace = RestoreBounds.IsEmpty ? null : RestoreBounds;
        }
        look.Compact = !look.Compact;
        look.Save();
        ShowParts();
        Place();
        Update();
        return true;
    }

    /// <summary>First back to the present, then back to the whole window.</summary>
    private bool StepOutOfCompact()
    {
        if (choice.Time == null)
        {
            return SwitchCompact();
        }
        FollowPresent();
        return true;
    }

    private ContextMenu CompactMenu()
    {
        var onTop = new MenuItem { Header = "Always on top", IsCheckable = true };
        onTop.Click += (_, _) =>
        {
            Topmost = look.OnTop = onTop.IsChecked;
            look.Save();
        };
        var whole = new MenuItem { Header = "Back to the whole window", InputGestureText = "Esc" };
        whole.Click += (_, _) => SwitchCompact();
        var update = new MenuItem();
        update.Click += async (_, _) => await UpdateAsync();
        var menu = new ContextMenu();
        menu.Items.Add(onTop);
        menu.Items.Add(whole);
        menu.Items.Add(update);
        menu.Opened += (_, _) =>
        {
            onTop.IsChecked = look.OnTop;
            update.Header = $"Update to version {Waiting} now";
            update.SetVisible(Waiting != null && UpdateButton.IsEnabled);
        };
        return menu;
    }

    /// <summary>The small window has no other place to say what the graph is about, and that there is a new version.</summary>
    private void ShowTitle(Scene scene)
    {
        title ??= Title;
        string name = look.Compact && scene.Row != null ? $"{Header.NameText.Text} – {title}" : title;
        Title = look.Compact && Waiting != null ? $"{name} (version {Waiting} is ready)" : name;
    }

    // ---- where the window is

    private void KeepPlace()
    {
        Rect place = RestoreBounds; // also when it is maximized or minimized
        if (place.IsEmpty)
        {
            return;
        }
        if (look.Compact)
        {
            look.CompactPlace = place;
            return;
        }
        (look.Width, look.Height) = (place.Width, place.Height);
        look.Maximized = WindowState == WindowState.Maximized;
    }

    /// <summary>Gives the window its size, and its place if it is known.</summary>
    private void Place()
    {
        bool compact = look.Compact;
        LimitSize();
        if (compact)
        {
            WindowState = WindowState.Normal;
            Move(look.CompactPlace is { } place && IsOnScreen(place) ? place : null, UsualCompact);
            return;
        }
        Rect? whole = wholePlace is { } before && IsOnScreen(before) ? before : null;
        bool known = look.Width >= Least.Width && look.Height >= Least.Height;
        Move(whole, known ? new Size(look.Width, look.Height) : Usual);
        if (look.Maximized)
        {
            WindowState = WindowState.Maximized;
        }
    }

    private void Move(Rect? to, Size size)
    {
        const double Spare = 20;
        Rect screen = SystemParameters.WorkArea;
        Width = Math.Min(to?.Width ?? size.Width, SystemParameters.VirtualScreenWidth);
        Height = Math.Min(to?.Height ?? size.Height, SystemParameters.VirtualScreenHeight);
        if (to is { } place)
        {
            WindowStartupLocation = WindowStartupLocation.Manual;
            (Left, Top) = (place.Left, place.Top);
            return;
        }
        (Width, Height) = (Math.Min(Width, screen.Width - Spare), Math.Min(Height, screen.Height - Spare));
        if (IsLoaded && Native.WorkAreaOf(this) is { } area) // it was smaller, perhaps in a corner
        {
            (Width, Height) = (Math.Min(Width, area.Width), Math.Min(Height, area.Height));
            Left = Math.Max(area.Left, Math.Min(Left, area.Right - Width));
            Top = Math.Max(area.Top, Math.Min(Top, area.Bottom - Height));
        }
    }

    /// <summary>Whether somebody could get hold of the title bar of a window there.</summary>
    private bool IsOnScreen(Rect place)
    {
        const double Side = 60;
        const double Bar = 20;
        return place.Width > 2 * Side
            && Native.IsOnMonitor(
                new Rect(place.Left + Side, place.Top + Bar / 2, place.Width - 2 * Side, Bar),
                VisualTreeHelper.GetDpi(this).DpiScaleX
            );
    }

    /// <summary>What is magnified needs more room, if the screen has it.</summary>
    private void LimitSize()
    {
        Size least = look.Compact ? LeastCompact : Least;
        double scale = look.Appearance.Scale;
        Rect screen = SystemParameters.WorkArea;
        MinWidth = Math.Min(least.Width * scale, screen.Width);
        MinHeight = Math.Min(least.Height * scale, screen.Height);
    }

    // ---- the size of everything

    private void OnWheel(object sender, MouseWheelEventArgs e)
    {
        if (Keyboard.Modifiers == ModifierKeys.Control)
        {
            e.Handled = true;
            Turn(e.Delta);
        }
    }

    /// <summary>Goes one step for each notch. Touchpads send many small parts of one.</summary>
    internal void Turn(int delta)
    {
        wheel = Math.Sign(wheel) == -Math.Sign(delta) ? delta : wheel + delta;
        int steps = (int)(wheel / Notch);
        if (steps != 0)
        {
            wheel -= steps * Notch;
            Magnify(steps);
        }
    }

    /// <summary>The keys that browsers have for this, together with Ctrl.</summary>
    internal bool Magnify(Key key)
    {
        switch (key)
        {
            case Key.OemPlus or Key.Add:
                Magnify(1);
                return true;
            case Key.OemMinus or Key.Subtract:
                Magnify(-1);
                return true;
            case Key.D0 or Key.NumPad0:
                SetAppearance(look.Appearance with { Scale = 1 });
                return true;
            default:
                return false;
        }
    }

    private void Magnify(int steps) => SetAppearance(look.Appearance.Scaled(steps));

    private void SetAppearance(Appearance appearance)
    {
        look.Appearance = appearance;
        look.Save();
        ShowAppearance();
    }

    private void ShowAppearance()
    {
        Magnifier.Apply(look.Appearance.Scale);
        LimitSize();
        Update();
    }
}
