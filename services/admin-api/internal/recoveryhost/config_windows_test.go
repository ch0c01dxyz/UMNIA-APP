package recoveryhost

import("path/filepath";"testing";"golang.org/x/sys/windows")

func TestProgramFilesAncestors(t *testing.T){
 path,err:=windows.KnownFolderPath(windows.FOLDERID_ProgramFiles,0)
 if err!=nil{t.Fatal(err)}
 for {
   if err:=stateObject(path,true,true);err!=nil{t.Fatalf("protected ancestor %s: %v",path,err)}
   parent:=filepath.Dir(path)
   if parent==path{break}
   path=parent
 }
}
