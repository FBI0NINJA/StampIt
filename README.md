# StampIt

**Change the dates on a folder of files, and their attributes, with a preview and one-click undo. Windows program.**
إنشاء أحمد سيد

<p align="center">
  <img src="docs/screenshot-set.png" width="720" alt="StampIt window with a preview of the new dates">
</p>

## What it does

- Point it at a folder (or one file) and it lists every file with its modified, accessed and created dates.
- Pick what the new dates should be:
  - **A date I pick**: every chosen date becomes exactly that moment.
  - **Move by**: each file keeps its own date, moved the same amount forward or back, in minutes, hours, days or weeks.
  - **Copy from a file**: every file takes the dates of one file you choose.
  - **Right now**: stamp everything with the current moment.
- Choose which dates change: modified, accessed, created. The others are left exactly as they were.
- Attributes too: read-only, hidden, archive and system can be left alone or set in the same pass.
- The preview shows every file as it is and as it will be, and highlights the rows that will change. Nothing is written until you press the button.
- Every change is saved to an undo file first, so **Undo last change** puts the old dates and attributes back.

<p align="center">
  <img src="docs/screenshot-done.png" width="720" alt="After changing ten files, with the undo file shown">
</p>

## How to run it

1. Download `StampIt.exe` from the [Releases](../../releases) page.
2. Double-click it. A window opens in your browser and stays as long as you use it.

The program is one file with no installer and no dependencies. It starts a small server on `127.0.0.1` that only this program can start, and it stops itself after an hour of no use.

You can also drop a folder on `StampIt.exe` to open it with that folder already loaded.

## From the command line

```
StampIt.exe -in "D:\Photos\2019" -mode set -set "2019-07-14 18:22:05" -fields modified,accessed
StampIt.exe -in "D:\Photos" -mode shift -shift -48h -fields modified -dry-run
StampIt.exe -in "D:\Scans" -attrs read-only,archive
StampIt.exe -undo last
```

| Flag | Meaning |
|------|---------|
| `-in` | file or folder to work on (without it, the window opens) |
| `-mode` | `set`, `shift` or `now` |
| `-set` | the date and time to stamp, `2026-01-31 14:30:00` |
| `-shift` | how far to move the dates, `90m`, `48h`, `-720h` |
| `-fields` | `modified`, `accessed`, `created` (comma separated, or `all`) |
| `-attrs` | `read-only`, `hidden`, `system`, `archive`, or `normal` to clear them |
| `-recursive` | include subfolders, on by default |
| `-ext` | only these extensions, `jpg,png` |
| `-dry-run` | show what would change and stop |
| `-json` | write the full report to a file |
| `-undo` | put back the dates saved in an undo file, or `last` |

## Files

```
main.go               the window, the local server and the command line
stamp.go              reading the dates, working out the changes, undo files
stamp_test.go         tests for the rules, the scan and the undo
index.html            the interface (embedded into the program)
platform_windows.go   Windows dates and attributes, the console and the file dialogs
platform_other.go     the same functions for other systems
```

## Build

Needs Go 1.21 or newer.

```
go build -o StampIt.exe .
go test ./...
```

## What was tested

- The rules have unit tests: reading typed dates in four formats and rejecting bad ones, refusing dates before 1601, the set / move / copy rules field by field, leaving the dates you did not choose untouched, the extension filter with and without subfolders, a missing folder, the report of a skipped created date where the system has none, applying a change and putting it back from the undo file, a run where nothing needs changing, a missing undo file, and setting and clearing the read-only attribute.
- The same source was built and run as a Linux program on a folder of ten sample files: the preview listed every file, a set to one date changed all ten, a move back by two days kept each file's own time of day, and `-undo last` put all ten back to their original dates, checked with `ls`.
- The screenshots on this page are from that Linux run. The created-date column is not available there, so it is greyed out in the pictures; on Windows it is read and written through the Windows file API.
- The `StampIt.exe` file is built from that source, but it was **not run on a Windows machine** by the author, and the part that reads and writes the Windows created date has not been run on Windows at all. If something does not work for you, please open an issue with your Windows version.

---

## بالعربي

**تغيير تواريخ الملفات وخصائصها لمجلد كامل، مع معاينة وإرجاع بضغطة واحدة. برنامج ويندوز.**
إنشاء أحمد سيد

- تختار مجلدًا أو ملفًا واحدًا، فيعرض كل ملف وتاريخ آخر تعديله وآخر فتحه وإنشائه.
- تختار التاريخ الجديد بأربع طرق: تاريخ تحدده، أو تحريك كل ملف بمقدار واحد إلى الأمام أو الخلف، أو نسخ تواريخ ملف مرجعي، أو الوقت الحالي.
- تحدد أي التواريخ تتغير: آخر تعديل، آخر فتح، تاريخ الإنشاء، والباقي يبقى كما هو.
- الخصائص أيضًا: للقراءة فقط، مخفي، أرشيف، نظام.
- المعاينة تعرض كل ملف قبل وبعد وتُبرز الصفوف التي ستتغير، ولا يُكتب شيء قبل الضغط على الزر.
- كل تغيير يُحفظ في ملف إرجاع أولًا، فزر «إرجاع آخر تغيير» يعيد التواريخ والخصائص القديمة.
- **الاختبار:** الكود له اختبارات آلية، وجُرّب البرنامج على لينكس بمجلد فيه عشرة ملفات: تحديد تاريخ، وتحريك يومين للخلف، ثم الإرجاع. ملف exe بُني من نفس الكود لكن **لم يُجرَّب على ويندوز** بواسطة المؤلف، وجزء تاريخ الإنشاء لم يُجرَّب على ويندوز إطلاقًا.

<p align="center">
  <img src="docs/screenshot-arabic.png" width="720" alt="الواجهة بالعربية">
</p>

## License

MIT
