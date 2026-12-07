package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/dop251/goja"
)

// The public event page is one document with a script that looks elements up by
// id. A lookup that returns null throws during startup and the visitor sees a
// blank page while the server answers 200. These tests RUN the script, against a
// small stand-in for the browser, with the same responses the server gives.

const bootPrelude = `
var INFO = %s;
var __ids = %s;
function mkEl(id){
  var el={id:id,style:{},children:[],textContent:"",innerHTML:"",value:"",disabled:false,className:"",href:""};
  var set={};
  el.classList={add:function(c){set[c]=1},remove:function(c){delete set[c]},toggle:function(c,on){if(on)set[c]=1;else delete set[c]},contains:function(c){return !!set[c]}};
  el.appendChild=function(c){el.children.push(c)}; el.insertBefore=function(){}; el.remove=function(){};
  el.setAttribute=function(){}; el.getAttribute=function(){return null};
  el.querySelectorAll=function(){return []}; el.querySelector=function(){return null};
  el.addEventListener=function(){}; el.focus=function(){}; el.closest=function(){return null}; el.click=function(){};
  return el;
}
var __els={}; __ids.forEach(function(i){__els[i]=mkEl(i)});
var document={getElementById:function(i){return __els.hasOwnProperty(i)?__els[i]:null},createElement:function(){return mkEl("new")},
  querySelectorAll:function(){return []},hidden:false,title:"",onkeydown:null,documentElement:{}};
var window={addEventListener:function(){},innerWidth:400,innerHeight:800};
var navigator={language:"fr"}; var location={pathname:"/e/spring-fair-2027",hash:""};
var localStorage={getItem:function(){return null},setItem:function(){}};
var history={}; var setInterval=function(){}; var setTimeout=function(){};
var __calls=[];
function P(v){ // a synchronous, chainable stand-in for a promise
  var p={_p:1,then:function(f){ if(!f)return p; var r=f(v); return (r&&r._p)?r:P(r) },catch:function(){return p},finally:function(f){f&&f();return p}};
  return p;
}
function fetch(u){
  __calls.push(u);
  var body=(u.indexOf("api/info")>=0)?JSON.stringify(INFO):JSON.stringify({ok:true,items:[],used_bytes:5,max_bytes:10,event_files:0,event_bytes:0});
  return P({status:200,json:function(){return P(JSON.parse(body))}});
}
`

const bootSummary = `JSON.stringify({
  fetched:__calls,
  title:__els["title"].textContent,
  appVisible:!__els["app"].classList.contains("hide"),
  gateVisible:!__els["gate"].classList.contains("hide"),
  uploadBarVisible:!__els["bar"].classList.contains("hide"),
  uploadButton:__els["add"].textContent,
  note:__els["sub"].textContent,
  reportLinkVisible:!__els["fb"].classList.contains("hide"),
  reportLinkText:__els["fb"].textContent,
  homeText:__els["home"].textContent,
  homeVisible:!__els["home"].classList.contains("hide"),
  credit:__els["credit"].innerHTML
})`

type boot struct {
	Fetched          []string `json:"fetched"`
	Title            string   `json:"title"`
	AppVisible       bool     `json:"appVisible"`
	GateVisible      bool     `json:"gateVisible"`
	UploadBarVisible bool     `json:"uploadBarVisible"`
	UploadButton     string   `json:"uploadButton"`
	Note             string   `json:"note"`
	ReportLinkShown  bool     `json:"reportLinkVisible"`
	ReportLinkText   string   `json:"reportLinkText"`
	HomeText         string   `json:"homeText"`
	HomeVisible      bool     `json:"homeVisible"`
	Credit           string   `json:"credit"`
}

// bootPage runs the page's script against stand-in elements built from the
// page's own markup, answering /api/info with info.
func bootPage(page string, info map[string]any) (*boot, error) {
	start := strings.Index(page, "<script>")
	if start < 0 {
		return nil, fmt.Errorf("no script in the page")
	}
	markup := page[:start]
	js := page[start+len("<script>") : strings.Index(page, "</script>")]
	var ids []string
	for _, m := range regexp.MustCompile(`id="([^"]+)"`).FindAllStringSubmatch(markup, -1) {
		ids = append(ids, m[1])
	}
	idsJSON, _ := json.Marshal(ids)
	infoJSON, _ := json.Marshal(info)
	vm := goja.New()
	if _, err := vm.RunString(fmt.Sprintf(bootPrelude, infoJSON, idsJSON) + js); err != nil {
		return nil, err
	}
	v, err := vm.RunString(bootSummary)
	if err != nil {
		return nil, err
	}
	var out boot
	if err := json.Unmarshal([]byte(v.String()), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func baseInfo() map[string]any {
	return map[string]any{
		"ok": true, "title": "Spring fair", "locked": false, "password": false, "view": true, "upload": true,
		"delete": "own", "delete_confirm": 2, "max_bytes": 524288000, "lang": "en", "feedback": true,
		"home": true, "portal": "My Drive", "credit": `<span id="credit-x">by Example</span>`, "closed": false,
	}
}

func TestEventPageBootsAndShowsTheGallery(t *testing.T) {
	b, err := bootPage(eventPage, baseInfo())
	if err != nil {
		t.Fatalf("the page script throws at startup (visitors would see a blank page): %v", err)
	}
	if !b.AppVisible || b.GateVisible {
		t.Errorf("the gallery must be shown: app=%v gate=%v", b.AppVisible, b.GateVisible)
	}
	if b.Title != "Spring fair" || !b.UploadBarVisible || b.UploadButton == "" {
		t.Errorf("title/upload not wired: %+v", b)
	}
	if !b.ReportLinkShown || b.ReportLinkText == "" {
		t.Errorf("the report-a-problem link must appear when enabled: %+v", b)
	}
	if !b.HomeVisible || b.HomeText != "My Drive" {
		t.Errorf("the footer link back to the base URL: %+v", b)
	}
	if !strings.Contains(b.Credit, "by Example") {
		t.Errorf("the operator credit fragment must be injected: %q", b.Credit)
	}
	joined := strings.Join(b.Fetched, " ")
	for _, want := range []string{"api/info", "api/list", "api/usage"} {
		if !strings.Contains(joined, want) {
			t.Errorf("the page never asked for %s (fetched %v)", want, b.Fetched)
		}
	}
}

func TestEventPageStates(t *testing.T) {
	locked := baseInfo()
	locked["locked"] = true
	if b, err := bootPage(eventPage, locked); err != nil || !b.GateVisible || b.AppVisible {
		t.Errorf("a locked gallery shows only the password gate: %+v %v", b, err)
	}
	closed := baseInfo()
	closed["closed"], closed["upload"], closed["delete"] = true, false, "none"
	b, err := bootPage(eventPage, closed)
	if err != nil || !b.AppVisible || b.UploadBarVisible || b.Note == "" {
		t.Errorf("a closed event is view-only with a notice: %+v %v", b, err)
	}
	off := baseInfo()
	off["feedback"], off["home"] = false, false
	if b, err := bootPage(eventPage, off); err != nil || b.ReportLinkShown || b.HomeVisible {
		t.Errorf("optional footer links must stay hidden when not configured: %+v %v", b, err)
	}
}

// The regression this exists for: markup that lost an element the script needs.
func TestBootCheckCatchesAMissingElement(t *testing.T) {
	broken := strings.Replace(eventPage, `<a href="#" id="fb" class="hide"></a>`, "", 1)
	if broken == eventPage {
		t.Fatal("test setup: the report link was not found in the page")
	}
	if _, err := bootPage(broken, baseInfo()); err == nil {
		t.Fatal("a page missing an element the script needs booted without error: the smoke test is not checking anything")
	}
}
