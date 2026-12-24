using System;

namespace TaskRecorder;

/// <summary>Finds round numbers for the upper end of a scale.</summary>
public static class Scale
{
    private static readonly double[] Digits = [1, 2, 4, 5, 8, 10]; // whose halves are round too

    /// <summary>The next round number that is not below a positive value.</summary>
    public static double RoundUp(double value)
    {
        const double Inexact = .9999; // so that 0.2 does not become 0.4
        double power = Math.Pow(10, Math.Floor(Math.Log10(value)));
        return power * Array.Find(Digits, d => d * power >= value * Inexact);
    }
}
