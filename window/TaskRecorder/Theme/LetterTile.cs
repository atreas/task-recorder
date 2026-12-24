using System.Collections.Generic;
using System.Globalization;
using System.Linq;
using System.Windows;
using System.Windows.Media;

namespace TaskRecorder.Theme;

/// <summary>A colored tile with one or two letters, for what has no icon.</summary>
internal static class LetterTile
{
    private const double Size = 32;

    private static readonly Color[] Colors =
    [
        Color.FromRgb(0x23, 0x70, 0xCD),
        Color.FromRgb(0xC4, 0x52, 0x1A),
        Color.FromRgb(0x00, 0x80, 0x6F),
        Color.FromRgb(0x8F, 0x64, 0x00),
        Color.FromRgb(0xB8, 0x34, 0x6F),
        Color.FromRgb(0x0A, 0x7D, 0x1B),
        Color.FromRgb(0x6A, 0x4C, 0xE2),
        Color.FromRgb(0xC2, 0x3B, 0x3C),
        Color.FromRgb(0x3E, 0x6E, 0x8E),
        Color.FromRgb(0x7A, 0x5C, 0x9E),
    ];

    private static readonly Dictionary<(string, Color), ImageSource> cache = [];

    public static ImageSource For(string name)
    {
        // string.GetHashCode is different in every run; this keeps the colors.
        uint hash = name.Aggregate(17u, (h, c) => unchecked(h * 31 + c));
        (string, Color) key = (Letters(name), Colors[hash % (uint)Colors.Length]);
        if (!cache.TryGetValue(key, out ImageSource tile))
        {
            tile = Draw(key.Item1, key.Item2);
            cache[key] = tile;
        }
        return tile;
    }

    internal static string Letters(string name)
    {
        string letters = new([.. name.Where(char.IsLetterOrDigit).Take(2)]);
        return letters.Length == 0 ? "?" : CultureInfo.InvariantCulture.TextInfo.ToTitleCase(letters.ToLowerInvariant());
    }

    private static DrawingImage Draw(string letters, Color color)
    {
        var typeface = new Typeface(new FontFamily("Segoe UI"), FontStyles.Normal, FontWeights.SemiBold, FontStretches.Normal);
        var text = new FormattedText(
            letters,
            CultureInfo.InvariantCulture,
            FlowDirection.LeftToRight,
            typeface,
            Size / 2,
            Brushes.White,
            1
        );
        var drawing = new DrawingGroup();
        using (DrawingContext context = drawing.Open())
        {
            context.DrawRoundedRectangle(Palette.Brush(color), null, new Rect(0, 0, Size, Size), 7, 7);
            context.DrawText(text, new Point((Size - text.Width) / 2, (Size - text.Height) / 2));
        }
        var tile = new DrawingImage(drawing);
        tile.Freeze();
        return tile;
    }
}
