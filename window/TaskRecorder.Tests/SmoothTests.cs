using System;
using System.Collections.Generic;
using System.Linq;
using System.Windows;
using TaskRecorder.Controls;
using Xunit;

namespace TaskRecorder.Tests;

public class SmoothTests
{
    [Fact]
    public void Steps_change_halfway_between_two_points() =>
        Assert.Equal(
            [new Point(0, 5), new Point(5, 5), new Point(5, 9), new Point(10, 9)],
            Painting.Steps([new Point(0, 5), new Point(10, 9)])
        );

    [Fact]
    public void Curves_go_through_every_point_and_never_beyond()
    {
        var random = new Random(1);
        Point[] points =
        [
            .. Enumerable.Range(0, 200).Select(i => new Point(i * 5 + random.NextDouble(), random.Next(3) == 0 ? 0 : random.Next(100))),
        ];

        List<Point> curve = Painting.Smooth(points);

        Assert.Equal(3 * (points.Length - 1), curve.Count);
        for (int i = 0; i + 1 < points.Length; i++)
        {
            double low = Math.Min(points[i].Y, points[i + 1].Y);
            double high = Math.Max(points[i].Y, points[i + 1].Y);
            Assert.InRange(curve[3 * i].Y, low - 1e-9, high + 1e-9); // a curve stays within its control points
            Assert.InRange(curve[3 * i + 1].Y, low - 1e-9, high + 1e-9);
            Assert.Equal(points[i + 1], curve[3 * i + 2]);
        }
    }
}
