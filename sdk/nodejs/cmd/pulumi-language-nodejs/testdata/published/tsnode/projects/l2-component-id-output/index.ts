import * as pulumi from "@pulumi/pulumi";
import * as componentid from "@pulumi/componentid";

const myComponent = new componentid.Component("myComponent", {id: "hello"});
export const componentId = myComponent.id;
