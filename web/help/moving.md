# Moving in

## Files that are on the server already

Everybody has a folder of their own in the folder for the files, with their name: on Unraid it is in the share `Attic`, for example `Attic/sam`. What is in `Attic/Shared` is for everybody. Copy things in there over the network or on the server itself, then open “Files”, and there they are. Nothing is imported or renamed.

A new folder is read at once, with all that is in it, and again while more is coming. What was copied into a folder Attic knew before is found when you open that folder, or within a day.

If Attic says it may not change something there, it belongs to another account on the server. On Unraid, Tools, “New Permissions” puts that right for the share.

## Google Drive, Dropbox, iCloud Drive

Choose “Add”, then “From another drive”. It says step by step how to get your files from there: all of them come as ZIP files, which Attic unpacks into one folder. Choose all parts at once, because a folder can be spread over several.

If the drive is on your computer already, it is simpler to drag its folder into Attic.

## Outline

In Outline choose Settings, Export, and take JSON. In Attic open Documents, and choose “Import” in the menu there. Pages, their order, pictures, attachments and links between pages come along, and earlier versions if they are in the export.

## Notion

Export as “Markdown & CSV”, with everything below, and import the ZIP file under Documents. Attic takes the long numbers out of the names and repairs the links.

## Obsidian and other notes

Import the folder with your notes under Documents. `[[Links]]` and `![[pictures]]` become links that work everywhere.
