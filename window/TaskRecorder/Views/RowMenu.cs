using System;
using System.Windows.Controls;
using System.Windows.Input;
using TaskRecorder.Controls;
using TaskRecorder.Model;

namespace TaskRecorder.Views;

/// <summary>What can be done with a line of a list, by right-clicking it or with the menu key.</summary>
internal static class RowMenu
{
    /// <param name="stop">Is called when the user wants to stop what a line stands for.</param>
    public static void AddTo(ListBox list, Action<Row> stop)
    {
        // Else a right click would select the line, and the menu belongs to a list that is gone by then.
        list.PreviewMouseRightButtonDown += (_, e) => e.Handled = e.OriginalSource.FindRow() != null;
        list.ContextMenu = new ContextMenu();
        list.ContextMenuOpening += (_, e) =>
        {
            list.ContextMenu.Items.Clear();
            if (e.OriginalSource.FindRow() is { } row)
            {
                Fill(list.ContextMenu, row, stop);
            }
            e.Handled = list.ContextMenu.Items.Count == 0; // then it does not open
        };
    }

    private static void Fill(ContextMenu menu, Row row, Action<Row> stop)
    {
        // The line may stand for something else by the time the user has decided.
        (string key, string? file, string? command) = (row.Key, row.WindowsFile, row.Command);
        if (Group.StandsForProcesses(key))
        {
            Add(menu, "Stop…", () => stop(new Row { Key = key }));
        }
        if (file != null)
        {
            Add(menu, "Open file location", () => Native.ShowInExplorer(file));
        }
        if (!string.IsNullOrEmpty(command))
        {
            Add(menu, "Copy command", () => Native.Copy(command!));
        }
    }

    private static void Add(ContextMenu menu, string text, Action action)
    {
        var item = new MenuItem { Header = text };
        item.Click += (_, _) => action();
        menu.Items.Add(item);
    }
}
