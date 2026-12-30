using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Threading.Tasks;
using System.Windows.Controls;
using TaskRecorder.Connection;
using TaskRecorder.Controls;
using TaskRecorder.Model;

namespace TaskRecorder.Views;

/// <summary>What can be done with a line of a list, by right-clicking it or with the menu key.</summary>
internal static class RowMenu
{
    /// <summary>
    /// The choices, highest first. Task Manager also has "Realtime", which can
    /// keep the mouse and the disks from working.
    /// </summary>
    private static readonly IReadOnlyList<(string Id, string Name)> Priorities =
    [
        ("high", "High"),
        ("above", "Above normal"),
        ("normal", "Normal"),
        ("below", "Below normal"),
        ("low", "Low"),
    ];

    /// <param name="list">Gets the menu.</param>
    /// <param name="targetOf">Returns what the row with a key stands for.</param>
    public static void AddTo(ListBox list, Func<string, Target?> targetOf)
    {
        // Else a right click would select the line, and the menu belongs to a list that is gone by then.
        list.PreviewMouseRightButtonDown += (_, e) => e.Handled = e.OriginalSource.FindRow() != null;
        list.ContextMenu = new ContextMenu();
        list.ContextMenuOpening += (_, e) =>
        {
            list.ContextMenu.Items.Clear();
            if (e.OriginalSource.FindRow() is { } row)
            {
                Fill(list.ContextMenu, row, targetOf);
            }
            e.Handled = list.ContextMenu.Items.Count == 0; // then it does not open
        };
    }

    internal static void Fill(ContextMenu menu, Row row, Func<string, Target?> targetOf)
    {
        // The line may stand for something else by the time the user has decided.
        (string key, string? file, string? command) = (row.Key, row.WindowsFile, row.Command);
        if (Group.StandsForProcesses(key) && targetOf(key) is { } target)
        {
            Add(menu, "Stop…", target.Stop);
            menu.Items.Add(new Separator());
            menu.Items.Add(PriorityMenu(target));
            Add(menu, "Set affinity…", target.ChooseThreads);
        }
        if (menu.Items.Count > 0 && (file != null || !string.IsNullOrEmpty(command)))
        {
            menu.Items.Add(new Separator());
        }
        if (file != null)
        {
            Add(menu, "Open file location", () => Native.ShowInExplorer(file));
            Add(menu, "Search online", () => Native.SearchOnline(Path.GetFileName(file)));
        }
        if (!string.IsNullOrEmpty(command))
        {
            Add(menu, "Copy command", () => Native.Copy(command!));
        }
        if (file != null)
        {
            Add(menu, "Properties", () => Native.ShowProperties(file));
        }
    }

    /// <summary>Which priority it is now is only known once the recorder has looked.</summary>
    private static MenuItem PriorityMenu(Target target)
    {
        var menu = new MenuItem { Header = "Set priority" };
        foreach ((string id, string name) in Priorities)
        {
            var item = new MenuItem { Header = name, Tag = id };
            item.Click += async (_, _) => await target.SetPriorityAsync(id);
            menu.Items.Add(item);
        }
        menu.SubmenuOpened += async (_, _) => await MarkAsync(menu, target);
        return menu;
    }

    private static async Task MarkAsync(MenuItem menu, Target target)
    {
        TuneAnswer now;
        try
        {
            now = await target.GetTuningAsync();
        }
        catch (RecorderException)
        {
            return; // choosing one will say what is wrong
        }
        foreach (MenuItem item in menu.Items.OfType<MenuItem>())
        {
            item.IsChecked = (string)item.Tag == now.Priority;
        }
    }

    private static void Add(ContextMenu menu, string text, Action action)
    {
        var item = new MenuItem { Header = text };
        item.Click += (_, _) => action();
        menu.Items.Add(item);
    }
}
